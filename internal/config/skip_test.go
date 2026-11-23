package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

// rulesSaid is each lint rule as its name and arguments, one string.
func rulesSaid(rules []config.Rule) []string {
	var out []string
	for _, rule := range rules {
		said := append([]string{rule.Name()}, rule.Args()...)
		out = append(out, strings.Join(said, " "))
	}
	return out
}

// a skip line keeps its one path, cleaned and with slashes.
func TestLintSkipKeepsItsPath(t *testing.T) {
	t.Parallel()
	cfg, err := folded("", "lint skip ./ferruccio//third_party/gogpu/\n")
	if err != nil {
		t.Fatal(err)
	}
	got := rulesSaid(cfg.Lint())
	if !slices.Equal(got, []string{"skip ferruccio/third_party/gogpu"}) {
		t.Errorf("lint: %q", got)
	}
}

// a skip is no rule: a .game that only skips keeps the dotfile's rules,
// the skip beside them.
func TestLintSkipAloneKeepsTheDotfilesRules(t *testing.T) {
	t.Parallel()
	home, tree := t.TempDir(), t.TempDir()
	dot := filepath.Join(home, ".config", "game", "config")
	openDir, openFile := os.FileMode(0o755), os.FileMode(0o644)
	if err := os.MkdirAll(filepath.Dir(dot), openDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dot, []byte("lint width 80\n"),
		openFile); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(tree, ".game")
	if err := os.WriteFile(game, []byte("lint skip v\n"),
		openFile); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home, home, tree)
	if err != nil {
		t.Fatal(err)
	}
	got := rulesSaid(cfg.Lint())
	if !slices.Equal(got, []string{"width 80", "skip v"}) {
		t.Errorf("lint: %q", got)
	}
}

// the strictest of several sets keeps every skip, one to a path.
func TestStrictestKeepsEverySkip(t *testing.T) {
	t.Parallel()
	got := rulesSaid(config.Strictest(
		[]config.Rule{config.Ruled("skip", "a")},
		[]config.Rule{config.Ruled("skip", "b"),
			config.Ruled("skip", "a")},
	))
	if !slices.Equal(got, []string{"skip a", "skip b"}) {
		t.Errorf("strictest: %q", got)
	}
}

// the anti-test: a skip with no path, two paths, or a path that is the
// repository or leaves it is refused.
func TestAntiLintSkipWantsOnePathInside(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"lint skip\n", "lint skip a b\n", "lint skip ../x\n",
		"lint skip /abs\n", "lint skip .\n", "lint skip a/../..\n",
	} {
		if _, err := folded("", line); err == nil {
			t.Errorf("%q parsed", line)
		}
	}
}

// the anti-test: omit is unchanged beside skip. a skip omits nothing
// from a release, and an omit skips nothing from the lint.
func TestAntiSkipIsNotOmit(t *testing.T) {
	t.Parallel()
	cfg, err := folded("", "lint skip vendored\nomit reports\n")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Omit(), []string{"reports"}) {
		t.Errorf("omit: %q", cfg.Omit())
	}
	if got := rulesSaid(cfg.Lint()); !slices.Equal(got,
		[]string{"skip vendored"}) {
		t.Errorf("lint: %q", got)
	}
}
