package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/config"
)

// treeAt makes a directory, with the settings or git marker given, and
// is the path.
func treeAt(t *testing.T, parts ...string) string {
	t.Helper()
	path := filepath.Join(parts...)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// markAs makes the directory a marker names inside dir.
func markAs(t *testing.T, dir, marker string) {
	t.Helper()
	treeAt(t, dir, marker)
}

// Root finds the settings two directories above where the person stood.
func TestRootFindsGame5TwoLevelsUp(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	markAs(t, top, ".git")
	markAs(t, top, ".game5")
	stood := treeAt(t, top, "azazel", "inner")
	if got := config.Root(stood); got != top {
		t.Errorf("root %s, want %s", got, top)
	}
}

// the dotfile .game marks a root too, and the nearest one wins.
func TestRootTakesTheNearestMarker(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	markAs(t, top, ".git")
	markAs(t, top, ".game5")
	member := treeAt(t, top, "member")
	if err := os.WriteFile(filepath.Join(member, ".game"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stood := treeAt(t, member, "sub")
	if got := config.Root(stood); got != member {
		t.Errorf("root %s, want the nearer %s", got, member)
	}
}

// the anti-test: settings above the git toplevel are not found.
func TestAntiRootStopsAtTheGitToplevel(t *testing.T) {
	t.Parallel()
	above := t.TempDir()
	markAs(t, above, ".game5")
	top := treeAt(t, above, "repo")
	markAs(t, top, ".git")
	stood := treeAt(t, top, "azazel")
	if got := config.Root(stood); got != stood {
		t.Errorf("root %s, want %s: the settings were above the toplevel",
			got, stood)
	}
}

// a worktree's .git is a file, and still the toplevel.
func TestAntiRootStopsAtAWorktreesGitFile(t *testing.T) {
	t.Parallel()
	above := t.TempDir()
	markAs(t, above, ".game5")
	top := treeAt(t, above, "work")
	if err := os.WriteFile(filepath.Join(top, ".git"), []byte("gitdir: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := config.Root(top); got != top {
		t.Errorf("root %s, want %s", got, top)
	}
}

// a directory that is the root already is its own root.
func TestRootOfTheRootIsItself(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	markAs(t, top, ".git")
	markAs(t, top, ".game5")
	if got := config.Root(top); got != top {
		t.Errorf("root %s, want %s", got, top)
	}
}

// with no settings anywhere, in a git tree or not, the root is the
// directory itself.
func TestRootWithNoSettingsIsTheDirectory(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	markAs(t, top, ".git")
	stood := treeAt(t, top, "a", "b")
	if got := config.Root(stood); got != stood {
		t.Errorf("in a git tree: root %s, want %s", got, stood)
	}
	bare := treeAt(t, t.TempDir(), "x")
	if got := config.Root(bare); got != bare {
		t.Errorf("in no git tree: root %s, want %s", got, bare)
	}
}

// ScopeOf is where the person stood from the root, and the whole tree
// at the root or outside it.
func TestScopeOfSaysWhereThePersonStood(t *testing.T) {
	t.Parallel()
	for _, each := range []struct{ root, dir, want string }{
		{"/r", "/r", "."},
		{"/r", "/r/azazel", "azazel"},
		{"/r", "/r/azazel/deep", "azazel/deep"},
		{"/r", "/elsewhere", "."},
		{"/r", "/r/../q", "."},
	} {
		if got := config.ScopeOf(each.root, each.dir); got != each.want {
			t.Errorf("%s in %s: %q, want %q", each.dir, each.root, got,
				each.want)
		}
	}
}

// a config is scoped to what it was given, and to the whole tree before.
func TestScopedKeepsTheScopeAndLeavesTheOriginal(t *testing.T) {
	t.Parallel()
	var plain config.Config
	scoped := plain.Scoped("azazel")
	if scoped.Scope() != "azazel" || plain.Scope() != "." {
		t.Errorf("scoped %q, plain %q", scoped.Scope(), plain.Scope())
	}
}
