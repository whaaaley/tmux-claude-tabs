package tabs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// tmuxServer is a tmux server of the test's own, reached through its -L socket, so the tests
// never touch the user's tmux.
type tmuxServer struct {
	t      *testing.T
	socket string
	env    []string
	pane   string
}

func startTmuxServer(t *testing.T) *tmuxServer {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the process checks read /proc")
	}
	s := &tmuxServer{t: t, socket: fmt.Sprintf("tabs-test-%d-%d", os.Getpid(), time.Now().UnixNano())}
	// Cleanup is registered before the server starts, so a failing setup step never leaks it.
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", s.socket, "kill-server").Run() })
	s.tmux("-f", "/dev/null", "new-session", "-d", "-x", "80", "-y", "24")
	s.tmux("new-window", "-d")

	s.pane = strings.TrimSpace(s.tmux("display-message", "-p", "-t", ":1", "#{pane_id}"))
	path := strings.TrimSpace(s.tmux("display-message", "-p", "#{socket_path}"))
	// Inside a pane, tmux finds its server through $TMUX, so the binary reaches this server and no other.
	s.env = append(os.Environ(), "TMUX="+path+",0,0", "TMUX_PANE="+s.pane, "XDG_RUNTIME_DIR="+t.TempDir())
	return s
}

func (s *tmuxServer) tmux(args ...string) string {
	s.t.Helper()
	out, err := exec.Command("tmux", append([]string{"-L", s.socket}, args...)...).CombinedOutput()
	if err != nil {
		s.t.Fatalf("tmux %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// style is the tab's own style; a failed query fails the test rather than reading as plain.
func (s *tmuxServer) style() string {
	s.t.Helper()
	return strings.TrimSpace(s.tmux("show-options", "-wqv", "-t", s.pane, "window-status-style"))
}

func (s *tmuxServer) run(binary string, args ...string) {
	s.t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = s.env
	if out, err := cmd.CombinedOutput(); err != nil {
		s.t.Fatalf("tmux-claude-tabs %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// buildBinary builds the program into the test's own folder, so each test's blink processes carry
// a path no other test shares. A blink still running when the test ends fails it, then is killed
// and waited for, so a leak is reported rather than hidden and never reaches the next test.
func buildBinary(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "tmux-claude-tabs")
	if out, err := exec.Command("go", "build", "-o", binary, "..").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		left := blinkers(binary)
		if len(left) == 0 {
			return
		}
		t.Errorf("blink processes outlived the test: %v", left)
		for _, pid := range left {
			if out, err := exec.Command("kill", "-KILL", pid).CombinedOutput(); err != nil {
				t.Errorf("kill %s: %v\n%s", pid, err, out)
			}
		}
		deadline := time.Now().Add(5 * time.Second)
		for len(blinkers(binary)) > 0 {
			if time.Now().After(deadline) {
				t.Errorf("blink processes survived kill: %v", blinkers(binary))
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	return binary
}

// blinkers lists the running blink processes of binary, read from /proc.
func blinkers(binary string) []string {
	entries, _ := os.ReadDir("/proc")
	var pids []string
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		if len(args) >= 2 && args[0] == binary && args[1] == "blink" {
			pids = append(pids, e.Name())
		}
	}
	return pids
}

// waitFor polls cond until it holds or the deadline passes, so no test depends on a fixed sleep.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestIntegrationAskBlinksTheTab(t *testing.T) {
	binary := buildBinary(t)
	s := startTmuxServer(t)

	s.run(binary, "ask", "--installed")

	waitFor(t, "the working style", func() bool { return s.style() == "bg=#6d4336" })
	waitFor(t, "the plain style", func() bool { return s.style() == "" })
	waitFor(t, "the working style again", func() bool { return s.style() == "bg=#6d4336" })
	s.run(binary, "off")
}

func TestIntegrationBlinkStops(t *testing.T) {
	cases := []struct {
		name   string
		after  func(s *tmuxServer, binary string)
		style  string
		closed bool
	}{
		{name: "on stops the blink and leaves the working style", after: func(s *tmuxServer, b string) { s.run(b, "on") }, style: "bg=#6d4336"},
		{name: "off stops the blink and leaves the tab plain", after: func(s *tmuxServer, b string) { s.run(b, "off") }, style: ""},
		{name: "closing the window stops the blink", after: func(s *tmuxServer, _ string) { s.tmux("kill-window", "-t", s.pane) }, closed: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			binary := buildBinary(t)
			s := startTmuxServer(t)
			s.run(binary, "ask")
			waitFor(t, "a blink process", func() bool { return len(blinkers(binary)) == 1 })

			c.after(s, binary)

			waitFor(t, "no blink process", func() bool { return len(blinkers(binary)) == 0 })
			if c.closed {
				if panes := s.tmux("list-panes", "-a", "-F", "#{pane_id}"); strings.Contains(panes, s.pane+"\n") {
					t.Errorf("pane %s is still open", s.pane)
				}
				return
			}
			if got := s.style(); got != c.style {
				t.Errorf("style = %q, want %q", got, c.style)
			}
		})
	}
}

func TestIntegrationSplitPanesShareOneBlink(t *testing.T) {
	binary := buildBinary(t)
	s := startTmuxServer(t)
	second := strings.TrimSpace(s.tmux("split-window", "-d", "-t", s.pane, "-P", "-F", "#{pane_id}"))
	other := *s
	other.pane = second
	other.env = append(append([]string{}, s.env...), "TMUX_PANE="+second)

	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			s.run(binary, "ask")
		}()
		go func() {
			defer wg.Done()
			other.run(binary, "ask")
		}()
	}
	wg.Wait()

	waitFor(t, "exactly one blink process", func() bool { return len(blinkers(binary)) == 1 })
	s.run(binary, "off")
	waitFor(t, "no blink process", func() bool { return len(blinkers(binary)) == 0 })
}

func TestIntegrationConcurrentCommandsLeaveOneBlink(t *testing.T) {
	binary := buildBinary(t)
	s := startTmuxServer(t)

	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		command := []string{"ask", "on", "off"}[i%3]
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.run(binary, command)
		}()
	}
	wg.Wait()
	s.run(binary, "ask")

	waitFor(t, "exactly one blink process", func() bool { return len(blinkers(binary)) == 1 })
	recorded := strings.TrimSpace(s.tmux("show-options", "-wqv", "-t", s.pane, "@claude-tabs-blink"))
	if running := blinkers(binary); len(running) != 1 || running[0] != recorded {
		t.Errorf("running blinks %v, want only the recorded %q", running, recorded)
	}
	s.run(binary, "off")
	waitFor(t, "no blink process", func() bool { return len(blinkers(binary)) == 0 })
}
