package tabs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// execTmux runs the real tmux, reaching the server named by the TMUX value it was given.
type execTmux struct {
	env []string
}

func newExecTmux(getenv func(string) string) execTmux {
	env := os.Environ()
	if server := getenv("TMUX"); server != "" {
		env = append(env, "TMUX="+server)
	}
	return execTmux{env: env}
}

func (t execTmux) Run(args ...string) (string, error) {
	cmd := exec.Command("tmux", args...)
	cmd.Env = t.env
	out, err := cmd.Output()
	return string(out), err
}

// startBlink runs this binary's hidden blink command for pane in a session of its own, detached
// from the hook that started it, and returns its process id.
func startBlink(binary string, env []string) func(string) (int, error) {
	return func(pane string) (int, error) {
		cmd := exec.Command(binary, "blink", pane)
		cmd.Env = env
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return 0, err
		}
		pid := cmd.Process.Pid
		return pid, cmd.Process.Release()
	}
}

// stopBlink kills pid only while it is still binary's blink command, so a reused process id is
// never killed, then waits for it to exit so it cannot set the style after the caller does.
func stopBlink(binary string) func(int) {
	return func(pid int) {
		out, err := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
		if err != nil || !strings.HasPrefix(strings.TrimSpace(string(out)), binary+" blink") {
			return
		}
		if syscall.Kill(pid, syscall.SIGTERM) != nil {
			return
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && syscall.Kill(pid, 0) == nil {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// lockWindow holds an exclusive lock on a file named for the tmux server and the window holding
// pane. The blink belongs to the window, so split panes of one window share its lock.
func lockWindow(getenv func(string) string, tmux Tmux) func(string) (func(), error) {
	return func(pane string) (func(), error) {
		window, err := tmux.Run("display-message", "-p", "-t", pane, "#{window_id}")
		if err != nil {
			return nil, err
		}
		dir, err := lockDir(getenv)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256([]byte(getenv("TMUX") + "\x00" + strings.TrimSpace(window)))
		path := filepath.Join(dir, "tmux-claude-tabs-"+hex.EncodeToString(sum[:8])+".lock")
		// O_NOFOLLOW and the owner check refuse a file another user planted in place of the lock.
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
		if err != nil {
			return nil, err
		}
		if err := ownedByMe(file); err != nil {
			return nil, errors.Join(err, file.Close())
		}
		// A hook must return, so the lock is taken with retries for a bounded time, never a blocking wait.
		deadline := time.Now().Add(3 * time.Second)
		for {
			err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			if err == nil {
				return func() { _ = file.Close() }, nil
			}
			if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
				return nil, errors.Join(fmt.Errorf("lock %s: %w", path, err), file.Close())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// lockDir is XDG_RUNTIME_DIR, which belongs to the user alone, or else a 0700 folder of the user's
// own in the temporary folder, checked to be a real folder the user owns.
func lockDir(getenv func(string) string) (string, error) {
	if dir := getenv("XDG_RUNTIME_DIR"); dir != "" {
		return dir, nil
	}
	dir := filepath.Join(os.TempDir(), "tmux-claude-tabs-"+strconv.Itoa(os.Getuid()))
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(stat.Uid) != os.Getuid() || info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s is not a private folder of this user's, so no lock was taken", dir)
	}
	return dir, nil
}

func ownedByMe(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Getuid() {
		return fmt.Errorf("%s belongs to another user, so no lock was taken", file.Name())
	}
	return nil
}
