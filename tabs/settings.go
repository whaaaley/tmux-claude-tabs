package tabs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const ownedFlag = "--installed"

// hook is one hook install writes: the Claude Code event, its matcher, and the command it runs.
type hook struct {
	event   string
	matcher string
	command string
}

// Claude Code reads matchers as JavaScript regular expressions, so the lookahead is valid there.
var hooks = []hook{
	{event: "UserPromptSubmit", command: "on"},
	{event: "PreToolUse", matcher: "^(?!AskUserQuestion$).*", command: "on"},
	{event: "PreToolUse", matcher: "AskUserQuestion", command: "ask"},
	{event: "PostToolUse", command: "on"},
	{event: "Stop", command: "off"},
	{event: "Notification", matcher: "idle_prompt", command: "off"},
}

// Install adds the hooks that run binary to the Claude Code settings file at path.
func Install(path, binary string) error { return install(path, binary, nil) }

// Uninstall removes the hooks Install added from the settings file at path.
func Uninstall(path string) error { return uninstall(path, nil) }

// install and uninstall call between, when it is not nil, after the first read and before the
// reread, so a test can write the file the way a concurrent writer would.
func install(path, binary string, between func()) error {
	return update(path, between, func(settings map[string]any) {
		groups := removeOwned(settings)
		for _, h := range hooks {
			group := map[string]any{"hooks": []any{map[string]any{
				"type":    "command",
				"command": shellQuote(binary) + " " + h.command + " " + ownedFlag,
			}}}
			if h.matcher != "" {
				group["matcher"] = h.matcher
			}
			list, _ := groups[h.event].([]any)
			groups[h.event] = append(list, group)
		}
		settings["hooks"] = groups
	})
}

func uninstall(path string, between func()) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return update(path, between, func(settings map[string]any) {
		groups := removeOwned(settings)
		if len(groups) == 0 {
			delete(settings, "hooks")
			return
		}
		settings["hooks"] = groups
	})
}

// removeOwned returns the settings' hooks without the ones install wrote, dropping any matcher
// group or event they leave empty, and keeping everything else as it was.
func removeOwned(settings map[string]any) map[string]any {
	groups, _ := settings["hooks"].(map[string]any)
	kept := map[string]any{}
	for event, value := range groups {
		list, ok := value.([]any)
		if !ok {
			kept[event] = value
			continue
		}
		var keptGroups []any
		for _, g := range list {
			group, ok := g.(map[string]any)
			if !ok {
				keptGroups = append(keptGroups, g)
				continue
			}
			inner, ok := group["hooks"].([]any)
			if !ok || len(inner) == 0 {
				keptGroups = append(keptGroups, g)
				continue
			}
			var keptHooks []any
			for _, h := range inner {
				if !owned(h) {
					keptHooks = append(keptHooks, h)
				}
			}
			if len(keptHooks) == 0 {
				continue
			}
			group["hooks"] = keptHooks
			keptGroups = append(keptGroups, group)
		}
		if len(keptGroups) > 0 {
			kept[event] = keptGroups
		}
	}
	return kept
}

// owned reports whether a hook entry is one install wrote: its program is named tmux-claude-tabs
// and its command ends with the installed flag.
func owned(entry any) bool {
	h, ok := entry.(map[string]any)
	if !ok {
		return false
	}
	command, ok := h["command"].(string)
	if !ok {
		return false
	}
	program, rest := firstShellWord(command)
	return filepath.Base(program) == "tmux-claude-tabs" && strings.HasSuffix(strings.TrimSpace(rest), ownedFlag)
}

// firstShellWord splits off a command's first word, undoing single quotes and backslash escapes.
func firstShellWord(command string) (string, string) {
	command = strings.TrimLeft(command, " ")
	var word strings.Builder
	for i := 0; i < len(command); i++ {
		switch c := command[i]; {
		case c == ' ':
			return word.String(), command[i:]
		case c == '\'':
			end := strings.IndexByte(command[i+1:], '\'')
			if end < 0 {
				word.WriteString(command[i+1:])
				return word.String(), ""
			}
			word.WriteString(command[i+1 : i+1+end])
			i += end + 1
		case c == '\\' && i+1 < len(command):
			word.WriteByte(command[i+1])
			i++
		default:
			word.WriteByte(c)
		}
	}
	return word.String(), ""
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// update applies change to the settings file and writes it through a temporary file and a rename.
// It rereads the file just before the rename and starts again from the new bytes when another
// writer changed it, refusing after three tries rather than drop that writer's change.
func update(path string, between func(), change func(map[string]any)) error {
	for range 3 {
		before, err := readOptional(path)
		if err != nil {
			return err
		}
		settings := map[string]any{}
		if len(bytes.TrimSpace(before)) > 0 {
			// UseNumber keeps every number's text, so rewriting never changes a value's precision.
			decoder := json.NewDecoder(bytes.NewReader(before))
			decoder.UseNumber()
			var decoded any
			if err := decoder.Decode(&decoded); err != nil {
				return fmt.Errorf("%s is not valid JSON, so it was left alone: %w", path, err)
			}
			// One value must fill the file, since a decoder stops after the first and would accept trailing text.
			if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
				return fmt.Errorf("%s has text after its JSON object, so it was left alone", path)
			}
			object, ok := decoded.(map[string]any)
			if !ok {
				return fmt.Errorf("%s does not hold a JSON object, so it was left alone", path)
			}
			settings = object
		}
		change(settings)
		out, err := json.MarshalIndent(settings, "", "  ")
		if err != nil {
			return err
		}
		out = append(out, '\n')

		if between != nil {
			between()
		}
		again, err := readOptional(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(before, again) {
			continue
		}
		return replaceFile(path, out)
	}
	return fmt.Errorf("%s changed while it was being written, three times; nothing was written", path)
}

func readOptional(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

// replaceFile writes data beside path and renames it into place, keeping the file's mode.
func replaceFile(path string, data []byte) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Chmod(mode); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
