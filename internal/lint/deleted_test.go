package lint_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lint"
	"github.com/janearc/game/internal/repo"
)

func TestLintAndHardenSkipActuallyDeletedTrackedFiles(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
	}
	git("init", "-q")
	for name, body := range map[string]string{
		"deleted.go": "package deleted\n",
		"deleted.md": "gone\n",
		"kept.go":    "package kept\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body),
			0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "deleted.go", "deleted.md", "kept.go")
	for _, name := range []string{"deleted.go", "deleted.md"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	work := repo.At(dir, repo.Exec())
	if _, err := described(t, config.Ruled("exclaim")).Run(work); err != nil {
		t.Fatalf("lint refused deleted files: %v", err)
	}
	if _, err := lint.Hardened(work); err != nil {
		t.Fatalf("harden refused deleted files: %v", err)
	}
}

func TestLintAndHardenRefuseDanglingSymlinks(t *testing.T) {
	for _, directory := range []bool{false, true} {
		name := "final"
		if directory {
			name = "intermediate"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			md, gofile := "link.md", "link.go"
			if directory {
				if err := os.Symlink("missing-dir", filepath.Join(dir, "link")); err != nil {
					t.Fatal(err)
				}
				md, gofile = "link/source.md", "link/source.go"
			} else {
				for _, name := range []string{md, gofile} {
					if err := os.Symlink("missing", filepath.Join(dir, name)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := described(t, config.Ruled("exclaim")).
				Run(tracking(t, dir, md)); err == nil {
				t.Fatal("lint skipped a dangling symlink")
			}
			if _, err := lint.Hardened(tracking(t, dir, gofile)); err == nil {
				t.Fatal("harden skipped a dangling symlink")
			}
		})
	}
}

func TestLintAndHardenRefuseUnreadableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read files with no permissions")
	}
	dir := t.TempDir()
	for _, name := range []string{"secret.md", "secret.go"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("unreadable"), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	}
	if _, err := described(t, config.Ruled("exclaim")).
		Run(tracking(t, dir, "secret.md")); err == nil {
		t.Error("lint skipped an unreadable file")
	}
	if _, err := lint.Hardened(tracking(t, dir, "secret.go")); err == nil {
		t.Error("harden skipped an unreadable file")
	}
}

func TestLintRejectsEscapingLinksToMissingFiles(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "missing")
	if err := os.Symlink(outside, filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	_, err := described(t, config.Ruled("exclaim")).
		Run(tracking(t, dir, "link.md"))
	if err == nil || strings.TrimSpace(err.Error()) == "" {
		t.Fatal("lint skipped an escaping symlink")
	}
}
