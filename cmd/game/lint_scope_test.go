package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// nested is a git tree with game's settings at its root, a lint rule
// that finds an exclamation mark, and a mark in a file of the root, of a
// nested azazel directory and of its sibling ferruccio.
func nested(t *testing.T, settings map[string]string) string {
	t.Helper()
	files := map[string]string{
		"root.md":          "root!\n",
		"azazel/a.md":      "azazel!\n",
		"azazel/deep/b.md": "deep!\n",
		"azazelx/c.md":     "sibling!\n",
		"ferruccio/f.md":   "ferruccio!\n",
	}
	for name, body := range settings {
		files[name] = body
	}
	dir := filepath.Join(t.TempDir(), "slayer")
	return gitTree(t, dir, files).Dir()
}

// lintedFrom is game lint run in dir, with its output and exit code.
func lintedFrom(t *testing.T, dir string) (string, int) {
	t.Helper()
	var out, errs bytes.Buffer
	code := runPzm([]string{"lint"}, dir, t.TempDir(), t.TempDir(),
		strings.NewReader(""), &out, &errs)
	return out.String() + errs.String(), code
}

// lint run from a directory below the root reads the root's settings and
// says only the findings in that directory.
func TestLintFromANestedDirectoryReadsTheRootsSettings(t *testing.T) {
	root := nested(t, map[string]string{".game5/rules.game": "lint exclaim\n"})
	said, code := lintedFrom(t, filepath.Join(root, "azazel"))
	if code == 0 {
		t.Errorf("exit %d, want the findings to fail:\n%s", code, said)
	}
	for _, want := range []string{"azazel/a.md:1", "azazel/deep/b.md:1"} {
		if !strings.Contains(said, want) {
			t.Errorf("no %s in:\n%s", want, said)
		}
	}
	for _, not := range []string{"root.md", "azazelx", "ferruccio"} {
		if strings.Contains(said, not) {
			t.Errorf("%s in what was said from azazel:\n%s", not, said)
		}
	}
}

// the anti-test: from the root every finding is said, as it was.
func TestAntiLintFromTheRootSaysEveryFinding(t *testing.T) {
	root := nested(t, map[string]string{".game5/rules.game": "lint exclaim\n"})
	said, _ := lintedFrom(t, root)
	for _, want := range []string{"root.md:1", "azazel/a.md:1",
		"azazelx/c.md:1", "ferruccio/f.md:1"} {
		if !strings.Contains(said, want) {
			t.Errorf("no %s in:\n%s", want, said)
		}
	}
}

// the anti-test: with no settings anywhere there is no root to find, and
// lint from a nested directory has no rules, as before.
func TestAntiLintFromANestedDirectoryWithNoSettingsHasNoRules(t *testing.T) {
	root := nested(t, nil)
	said, code := lintedFrom(t, filepath.Join(root, "azazel"))
	if code != 0 || strings.Contains(said, "a.md") ||
		strings.Contains(said, "lint: clean") {
		t.Errorf("exit %d from a tree with no settings:\n%s", code, said)
	}
}
