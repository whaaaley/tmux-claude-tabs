package tabs

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeTmux keeps window and global options the way tmux does for the calls the package makes.
type fakeTmux struct {
	window map[string]string
	global map[string]string
	calls  int
	failAt int
}

func newFakeTmux() *fakeTmux {
	return &fakeTmux{window: map[string]string{}, global: map[string]string{}}
}

func (f *fakeTmux) Run(args ...string) (string, error) {
	f.calls++
	if f.failAt > 0 && f.calls >= f.failAt {
		return "", errors.New("no such window")
	}
	switch {
	case len(args) >= 3 && args[0] == "show-options" && args[1] == "-gqv":
		return f.global[args[2]], nil
	case len(args) >= 5 && args[0] == "show-options" && args[1] == "-wqv":
		return f.window[args[4]], nil
	case len(args) >= 5 && args[0] == "set-option" && args[1] == "-wu":
		delete(f.window, args[4])
		return "", nil
	case len(args) >= 6 && args[0] == "set-option" && args[1] == "-w":
		f.window[args[4]] = args[5]
		return "", nil
	}
	return "", errors.New("unexpected tmux call: " + strings.Join(args, " "))
}

type blinkLog struct {
	started []int
	stopped []int
	next    int
}

func fakeWindow(t *fakeTmux, log *blinkLog) Window {
	return Window{
		Tmux: t,
		Pane: "%1",
		StartBlink: func(string) (int, error) {
			log.next++
			log.started = append(log.started, log.next)
			return log.next, nil
		},
		StopBlink: func(pid int) { log.stopped = append(log.stopped, pid) },
		Lock:      func(string) (func(), error) { return func() {}, nil },
	}
}

func TestStateTransitions(t *testing.T) {
	cases := []struct {
		name      string
		before    map[string]string
		color     string
		do        func(Window) error
		style     string
		blink     string
		started   int
		stoppedID []int
	}{
		{name: "on sets the default working color", do: Window.On, style: "bg=#6d4336"},
		{name: "on uses the color the user set", color: "#123456", do: Window.On, style: "bg=#123456"},
		{name: "on stops a running blink", before: map[string]string{"@claude-tabs-blink": "7"}, do: Window.On, style: "bg=#6d4336", stoppedID: []int{7}},
		{name: "ask starts a blink and records it", do: Window.Ask, blink: "1", started: 1},
		{name: "a second ask replaces the first blink", before: map[string]string{"@claude-tabs-blink": "7"}, do: Window.Ask, blink: "1", started: 1, stoppedID: []int{7}},
		{name: "off clears the style and stops the blink", before: map[string]string{"window-status-style": "bg=#6d4336", "@claude-tabs-blink": "7"}, do: Window.Off, stoppedID: []int{7}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tmux := newFakeTmux()
			for k, v := range c.before {
				tmux.window[k] = v
			}
			if c.color != "" {
				tmux.global["@claude-tabs-working-bg"] = c.color
			}
			log := &blinkLog{}

			if err := c.do(fakeWindow(tmux, log)); err != nil {
				t.Fatal(err)
			}

			// Ask leaves the style to the blink process it starts, so its cases want no style here.
			if got := tmux.window["window-status-style"]; got != c.style {
				t.Errorf("style = %q, want %q", got, c.style)
			}
			if got := tmux.window["@claude-tabs-blink"]; got != c.blink {
				t.Errorf("blink option = %q, want %q", got, c.blink)
			}
			if len(log.started) != c.started {
				t.Errorf("started %d blinks, want %d", len(log.started), c.started)
			}
			if !equalInts(log.stopped, c.stoppedID) {
				t.Errorf("stopped %v, want %v", log.stopped, c.stoppedID)
			}
		})
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestBlinkAlternatesUntilTmuxFails(t *testing.T) {
	tmux := newFakeTmux()
	tmux.failAt = 6
	seen := map[string]bool{}
	tmuxRun := tmux.Run
	recorder := tmuxFunc(func(args ...string) (string, error) {
		out, err := tmuxRun(args...)
		if err == nil {
			seen[tmux.window["window-status-style"]] = true
		}
		return out, err
	})

	done := make(chan struct{})
	go func() {
		Blink(recorder, "%1", "bg=#6d4336", time.Millisecond)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("blink kept running after tmux failed")
	}
	if !seen["bg=#6d4336"] || !seen[""] {
		t.Errorf("blink showed %v, want both the working style and plain", seen)
	}
}

type tmuxFunc func(args ...string) (string, error)

func (f tmuxFunc) Run(args ...string) (string, error) { return f(args...) }

func TestRunUsage(t *testing.T) {
	cases := []struct {
		name string
		args []string
		pane string
		tmux string
		code int
	}{
		// A socket that does not exist makes every tmux call fail, as it would for a dead server.
		{name: "on inside tmux succeeds when tmux fails", args: []string{"on"}, pane: "%1", tmux: "/nonexistent/tabs-test.sock,0,0", code: 0},
		{name: "ask inside tmux succeeds when tmux fails", args: []string{"ask"}, pane: "%1", tmux: "/nonexistent/tabs-test.sock,0,0", code: 0},
		{name: "no command is bad usage", args: nil, code: 2},
		{name: "an unknown command is bad usage", args: []string{"blue"}, code: 2},
		{name: "on outside tmux succeeds and does nothing", args: []string{"on"}, code: 0},
		{name: "ask outside tmux succeeds and does nothing", args: []string{"ask"}, code: 0},
		{name: "off with the installed flag outside tmux succeeds", args: []string{"off", "--installed"}, code: 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(key string) string {
				switch key {
				case "TMUX_PANE":
					return c.pane
				case "TMUX":
					return c.tmux
				case "XDG_RUNTIME_DIR":
					return t.TempDir()
				}
				return ""
			}
			var stdout, stderr bytes.Buffer

			code := Run(c.args, getenv, strings.NewReader(`{"hook_event_name":"Stop"}`), &stdout, &stderr)

			if code != c.code {
				t.Errorf("exit %d, want %d (stderr %q)", code, c.code, stderr.String())
			}
			if c.code == 2 && !strings.Contains(stderr.String(), "usage:") {
				t.Errorf("stderr %q, want the usage", stderr.String())
			}
		})
	}
}
