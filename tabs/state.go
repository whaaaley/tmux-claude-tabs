package tabs

import (
	"strconv"
	"strings"
	"time"
)

const (
	workingOption = "@claude-tabs-working-bg"
	blinkOption   = "@claude-tabs-blink"
	defaultColor  = "#6d4336"
)

// Tmux runs one tmux command and returns its standard output.
type Tmux interface {
	Run(args ...string) (string, error)
}

// Window is one Claude Code session's tab: the pane tmux names it by, and how to reach tmux and
// the blink process for it.
type Window struct {
	Tmux       Tmux
	Pane       string
	StartBlink func(pane string) (int, error)
	StopBlink  func(pid int)
	Lock       func(pane string) (func(), error)
}

// On shows the tab as working.
func (w Window) On() error {
	return w.locked(func() error {
		_, err := w.Tmux.Run("set-option", "-w", "-t", w.Pane, "window-status-style", workingStyle(w.Tmux))
		return err
	})
}

// Ask starts a blink and records its process, leaving the style to the blink.
func (w Window) Ask() error {
	return w.locked(func() error {
		pid, err := w.StartBlink(w.Pane)
		if err != nil {
			return err
		}
		_, err = w.Tmux.Run("set-option", "-w", "-t", w.Pane, blinkOption, strconv.Itoa(pid))
		return err
	})
}

// Off returns the tab to the user's own style.
func (w Window) Off() error {
	return w.locked(func() error {
		_, err := w.Tmux.Run("set-option", "-wu", "-t", w.Pane, "window-status-style")
		return err
	})
}

// locked runs set for this window alone, after stopping any blink, so a blink is always recorded
// before the next command looks for it.
func (w Window) locked(set func() error) error {
	unlock, err := w.Lock(w.Pane)
	if err != nil {
		return err
	}
	defer unlock()

	out, err := w.Tmux.Run("show-options", "-wqv", "-t", w.Pane, blinkOption)
	if err != nil {
		return err
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(out)); err == nil {
		w.StopBlink(pid)
	}
	if _, err := w.Tmux.Run("set-option", "-wu", "-t", w.Pane, blinkOption); err != nil {
		return err
	}
	return set()
}

func workingStyle(t Tmux) string {
	color, err := t.Run("show-options", "-gqv", workingOption)
	color = strings.TrimSpace(color)
	if err != nil || color == "" {
		color = defaultColor
	}
	return "bg=" + color
}

// Blink swaps the pane's tab between style and plain every period until a tmux call fails, which
// happens once the window or its server is gone.
func Blink(t Tmux, pane, style string, period time.Duration) {
	for {
		if _, err := t.Run("set-option", "-w", "-t", pane, "window-status-style", style); err != nil {
			return
		}
		time.Sleep(period)
		if _, err := t.Run("set-option", "-wu", "-t", pane, "window-status-style"); err != nil {
			return
		}
		time.Sleep(period)
	}
}
