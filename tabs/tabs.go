package tabs

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const usage = "usage: tmux-claude-tabs on|ask|off|install|uninstall"

// Run is the whole program: it returns the exit code and writes only to the writers it is given.
// Claude Code passes each hook's event on stdin, which no command needs, so it is never read.
func Run(args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	if n := len(args); n > 1 && args[n-1] == ownedFlag {
		args = args[:n-1]
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	switch args[0] {
	case "on", "ask", "off":
		if len(args) != 1 {
			break
		}
		// A hook must never interrupt a Claude Code session, so every outcome here exits 0.
		if err := runState(args[0], getenv); err != nil {
			fmt.Fprintf(stderr, "tmux-claude-tabs %s: %v\n", args[0], err)
		}
		return 0
	case "blink":
		if len(args) != 2 {
			break
		}
		tmux := newExecTmux(getenv)
		Blink(tmux, args[1], workingStyle(tmux), 500*time.Millisecond)
		return 0
	case "install", "uninstall":
		if len(args) != 1 {
			break
		}
		path := filepath.Join(getenv("HOME"), ".claude", "settings.json")
		var err error
		if args[0] == "install" {
			var binary string
			binary, err = executable()
			if err == nil {
				err = Install(path, binary)
			}
		} else {
			err = Uninstall(path)
		}
		if err != nil {
			fmt.Fprintf(stderr, "tmux-claude-tabs %s: %v\n", args[0], err)
			return 1
		}
		fmt.Fprintf(stdout, "%sed the hooks in %s\n", args[0], path)
		return 0
	}
	fmt.Fprintln(stderr, usage)
	return 2
}

func runState(command string, getenv func(string) string) error {
	pane := getenv("TMUX_PANE")
	if pane == "" {
		return nil
	}
	binary, err := executable()
	if err != nil {
		return err
	}
	tmux := newExecTmux(getenv)
	w := Window{
		Tmux:       tmux,
		Pane:       pane,
		StartBlink: startBlink(binary, tmux.env),
		StopBlink:  stopBlink(binary),
		Lock:       lockWindow(getenv, tmux),
	}
	switch command {
	case "on":
		return w.On()
	case "ask":
		return w.Ask()
	}
	return w.Off()
}

// executable is this binary's real path, so the hooks and the blink name it the same way.
func executable() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}
