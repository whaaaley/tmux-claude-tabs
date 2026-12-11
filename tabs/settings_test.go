package tabs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const userSettings = `{
  "model": "opus",
  "hooks": {
    "Stop": [{ "matcher": "", "hooks": [{ "type": "command", "command": "notify-send done", "timeout": 5 }] }],
    "PreToolUse": [{ "matcher": "Bash", "hooks": [{ "type": "command", "command": "'/opt/tmux-claude-tabs' on" }] }]
  }
}
`

func writeSettings(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if body != "" {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func readSettings(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatalf("settings are not valid JSON: %v\n%s", err, raw)
	}
	return settings
}

// commandsIn lists every hook command in the settings, as "Event matcher: command".
func commandsIn(t *testing.T, settings map[string]any) []string {
	t.Helper()
	hooks, _ := settings["hooks"].(map[string]any)
	var out []string
	for event, groups := range hooks {
		for _, g := range groups.([]any) {
			group := g.(map[string]any)
			matcher, _ := group["matcher"].(string)
			for _, h := range group["hooks"].([]any) {
				out = append(out, event+" "+matcher+": "+h.(map[string]any)["command"].(string))
			}
		}
	}
	return out
}

func countContaining(list []string, part string) int {
	n := 0
	for _, s := range list {
		if strings.Contains(s, part) {
			n++
		}
	}
	return n
}

func TestInstall(t *testing.T) {
	t.Run("a missing settings file is created with the six hooks", func(t *testing.T) {
		path := writeSettings(t, "")

		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		commands := commandsIn(t, readSettings(t, path))
		if got := countContaining(commands, "--installed"); got != 6 {
			t.Errorf("%d installed hooks, want 6: %v", got, commands)
		}
		for _, want := range []string{
			"UserPromptSubmit : '/usr/bin/tmux-claude-tabs' on --installed",
			"PreToolUse ^(?!AskUserQuestion$).*: '/usr/bin/tmux-claude-tabs' on --installed",
			"PreToolUse AskUserQuestion: '/usr/bin/tmux-claude-tabs' ask --installed",
			"PostToolUse : '/usr/bin/tmux-claude-tabs' on --installed",
			"Stop : '/usr/bin/tmux-claude-tabs' off --installed",
			"Notification idle_prompt: '/usr/bin/tmux-claude-tabs' off --installed",
		} {
			if countContaining(commands, want) != 1 {
				t.Errorf("missing %q in %v", want, commands)
			}
		}
	})

	t.Run("the user's own hooks and settings are kept exactly", func(t *testing.T) {
		path := writeSettings(t, userSettings)

		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		settings := readSettings(t, path)
		if settings["model"] != "opus" {
			t.Errorf("model = %v, want opus", settings["model"])
		}
		stop := settings["hooks"].(map[string]any)["Stop"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
		if stop["command"] != "notify-send done" || stop["timeout"] != float64(5) {
			t.Errorf("the user's Stop hook changed: %v", stop)
		}
	})

	t.Run("a user hook calling tmux-claude-tabs without the flag is never taken over", func(t *testing.T) {
		path := writeSettings(t, userSettings)

		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		commands := commandsIn(t, readSettings(t, path))
		if countContaining(commands, "PreToolUse Bash: '/opt/tmux-claude-tabs' on") != 1 {
			t.Errorf("the user's own tmux-claude-tabs hook is gone: %v", commands)
		}
	})

	t.Run("installing twice changes nothing", func(t *testing.T) {
		path := writeSettings(t, userSettings)
		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}
		once, _ := os.ReadFile(path)

		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		twice, _ := os.ReadFile(path)
		if string(once) != string(twice) {
			t.Errorf("second install changed the file:\n%s\n---\n%s", once, twice)
		}
	})

	t.Run("installing from a new path replaces the old hooks", func(t *testing.T) {
		path := writeSettings(t, "")
		if err := Install(path, "/old/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		if err := Install(path, "/new/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		commands := commandsIn(t, readSettings(t, path))
		if countContaining(commands, "/old/") != 0 || countContaining(commands, "/new/") != 6 {
			t.Errorf("want only the new path's six hooks: %v", commands)
		}
	})

	t.Run("a path with spaces and a quote is quoted for the shell", func(t *testing.T) {
		path := writeSettings(t, "")

		if err := Install(path, "/home/me/my bin/it's/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		commands := commandsIn(t, readSettings(t, path))
		want := `Stop : '/home/me/my bin/it'\''s/tmux-claude-tabs' off --installed`
		if countContaining(commands, want) != 1 {
			t.Errorf("missing %q in %v", want, commands)
		}
	})

	t.Run("a settings file that is not JSON is refused and left alone", func(t *testing.T) {
		path := writeSettings(t, "{ not json")

		err := Install(path, "/usr/bin/tmux-claude-tabs")

		if err == nil {
			t.Fatal("install accepted settings that are not JSON")
		}
		if raw, _ := os.ReadFile(path); string(raw) != "{ not json" {
			t.Errorf("the file changed to %q", raw)
		}
	})

	t.Run("numbers are written back exactly as they were", func(t *testing.T) {
		path := writeSettings(t, `{"cleanupPeriodDays": 12345678901234567890, "ratio": 1.10}`)

		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		raw, _ := os.ReadFile(path)
		for _, want := range []string{"12345678901234567890", "1.10"} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("the number %s changed:\n%s", want, raw)
			}
		}
	})

	t.Run("settings that are not a JSON object are refused and left alone", func(t *testing.T) {
		for _, body := range []string{"null", "[]", `"text"`, `{"model": "opus"} garbage`, `{"a": 1} {"b": 2}`} {
			path := writeSettings(t, body)

			err := Install(path, "/usr/bin/tmux-claude-tabs")

			if err == nil {
				t.Errorf("install accepted %s", body)
			}
			if raw, _ := os.ReadFile(path); string(raw) != body {
				t.Errorf("the file changed from %s to %s", body, raw)
			}
		}
	})

	t.Run("a change another writer makes before the reread is kept", func(t *testing.T) {
		path := writeSettings(t, userSettings)
		writer := func() {
			changed := strings.Replace(userSettings, `"opus"`, `"sonnet"`, 1)
			if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		if err := install(path, "/usr/bin/tmux-claude-tabs", writer); err != nil {
			t.Fatal(err)
		}

		settings := readSettings(t, path)
		if settings["model"] != "sonnet" {
			t.Errorf("model = %v, want the other writer's sonnet", settings["model"])
		}
		if got := countContaining(commandsIn(t, settings), "--installed"); got != 6 {
			t.Errorf("%d installed hooks, want 6", got)
		}
	})

	t.Run("a file that keeps changing is refused after three tries", func(t *testing.T) {
		path := writeSettings(t, userSettings)
		tries := 0
		last := ""
		writer := func() {
			tries++
			last = strings.Replace(userSettings, `"opus"`, `"model-`+string(rune('a'+tries))+`"`, 1)
			if err := os.WriteFile(path, []byte(last), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		err := install(path, "/usr/bin/tmux-claude-tabs", writer)

		if err == nil {
			t.Fatal("install wrote over a file that kept changing")
		}
		if tries != 3 {
			t.Errorf("install tried %d times, want 3", tries)
		}
		if raw, _ := os.ReadFile(path); string(raw) != last {
			t.Errorf("the last writer's settings were changed:\n%s\nwant\n%s", raw, last)
		}
	})
}

func TestUninstall(t *testing.T) {
	t.Run("only the installed hooks and the groups they leave empty are removed", func(t *testing.T) {
		path := writeSettings(t, userSettings)
		before, _ := os.ReadFile(path)
		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		if err := Uninstall(path); err != nil {
			t.Fatal(err)
		}

		var want, got any
		_ = json.Unmarshal(before, &want)
		raw, _ := os.ReadFile(path)
		_ = json.Unmarshal(raw, &got)
		wantJSON, _ := json.Marshal(want)
		gotJSON, _ := json.Marshal(got)
		if string(wantJSON) != string(gotJSON) {
			t.Errorf("uninstall did not restore the user's settings:\nwant %s\n got %s", wantJSON, gotJSON)
		}
	})

	t.Run("a hook group the user left empty is kept", func(t *testing.T) {
		path := writeSettings(t, `{"hooks": {"Stop": [{"matcher": "", "hooks": []}]}}`)
		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		if err := Uninstall(path); err != nil {
			t.Fatal(err)
		}

		stop, _ := readSettings(t, path)["hooks"].(map[string]any)["Stop"].([]any)
		if len(stop) != 1 {
			t.Fatalf("Stop groups = %v, want the user's one empty group", stop)
		}
		if inner, ok := stop[0].(map[string]any)["hooks"].([]any); !ok || len(inner) != 0 {
			t.Errorf("the user's empty group became %v", stop[0])
		}
	})

	t.Run("settings with no hooks key are left without one", func(t *testing.T) {
		path := writeSettings(t, `{"model": "opus"}`)
		if err := Install(path, "/usr/bin/tmux-claude-tabs"); err != nil {
			t.Fatal(err)
		}

		if err := Uninstall(path); err != nil {
			t.Fatal(err)
		}

		if _, ok := readSettings(t, path)["hooks"]; ok {
			t.Error("uninstall left an empty hooks key")
		}
	})
}
