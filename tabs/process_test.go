package tabs

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestLockDir(t *testing.T) {
	noRuntimeDir := func(string) string { return "" }

	t.Run("XDG_RUNTIME_DIR is used when it is set", func(t *testing.T) {
		runtimeDir := t.TempDir()

		dir, err := lockDir(func(key string) string {
			if key == "XDG_RUNTIME_DIR" {
				return runtimeDir
			}
			return ""
		})

		if err != nil || dir != runtimeDir {
			t.Errorf("lockDir = %q, %v; want %q", dir, err, runtimeDir)
		}
	})

	t.Run("without it, a private folder of the user's own is made in the temporary folder", func(t *testing.T) {
		t.Setenv("TMPDIR", t.TempDir())

		dir, err := lockDir(noRuntimeDir)

		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(os.TempDir(), "tmux-claude-tabs-"+strconv.Itoa(os.Getuid()))
		info, statErr := os.Lstat(dir)
		if dir != want || statErr != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("lockDir = %q (%v), want %q with mode 0700", dir, info.Mode(), want)
		}
	})

	t.Run("a folder others can write to is refused", func(t *testing.T) {
		t.Setenv("TMPDIR", t.TempDir())
		open := filepath.Join(os.TempDir(), "tmux-claude-tabs-"+strconv.Itoa(os.Getuid()))
		if err := os.Mkdir(open, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(open, 0o777); err != nil {
			t.Fatal(err)
		}

		if _, err := lockDir(noRuntimeDir); err == nil {
			t.Error("lockDir accepted a folder others can write to")
		}
	})

	t.Run("a symlink in place of the folder is refused", func(t *testing.T) {
		t.Setenv("TMPDIR", t.TempDir())
		target := t.TempDir()
		if err := os.Symlink(target, filepath.Join(os.TempDir(), "tmux-claude-tabs-"+strconv.Itoa(os.Getuid()))); err != nil {
			t.Fatal(err)
		}

		if _, err := lockDir(noRuntimeDir); err == nil {
			t.Error("lockDir followed a symlink")
		}
	})
}
