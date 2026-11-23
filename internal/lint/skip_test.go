package lint_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lint"
)

// tooWide is a line of prose past the width the skip tests lint to.
const tooWide = "a line of prose that runs well past twelve columns\n"

// skipWidth is the width the skip tests lint to, as a lint line says it.
const skipWidth = "12"

// filesOf is the file of each finding, sorted.
func filesOf(found []lint.Finding) []string {
	var out []string
	for _, one := range found {
		out = append(out, one.File())
	}
	slices.Sort(out)
	return out
}

// the same file is linted outside a skipped path and not under it, at
// any depth under it.
func TestLintSkipReadsNothingUnderThePath(t *testing.T) {
	t.Parallel()
	linter := described(t, config.Ruled("width", skipWidth),
		config.Ruled("skip", "native/third_party/gogpu"))
	found := ranOn(t, linter, map[string]string{
		"native/third_party/gogpu/README.md":      tooWide,
		"native/third_party/gogpu/deep/x/doc.md":  tooWide,
		"native/README.md":                        tooWide,
		"native/third_party/gogpu-fork/README.md": tooWide,
	})
	want := []string{"native/README.md",
		"native/third_party/gogpu-fork/README.md"}
	if got := filesOf(found); !slices.Equal(got, want) {
		t.Errorf("findings in %q, want %q", got, want)
	}
}

// a skip may name one file; the file beside it is still linted.
func TestLintSkipTakesAFile(t *testing.T) {
	t.Parallel()
	linter := described(t, config.Ruled("width", skipWidth),
		config.Ruled("skip", "a/x.md"))
	found := ranOn(t, linter, map[string]string{
		"a/x.md": tooWide, "a/x.md.d/y.md": tooWide, "a/xy.md": tooWide,
	})
	want := []string{"a/x.md.d/y.md", "a/xy.md"}
	if got := filesOf(found); !slices.Equal(got, want) {
		t.Errorf("findings in %q, want %q", got, want)
	}
}

// staticcheck's findings under a skipped path are dropped, and its
// findings elsewhere kept.
func TestLintSkipDropsStaticcheckUnderThePath(t *testing.T) {
	bin := t.TempDir()
	executable(t, filepath.Join(bin, "staticcheck"),
		"echo 'vendored/x.go:3:1: upstream'\n"+
			"echo 'mine/x.go:3:1: ours'\n")
	onPath(t, bin)
	linter := described(t, config.Ruled("skip", "vendored"))
	found, err := linter.Run(at(t, goFixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	got := texts(found)
	if !slices.Equal(got, []string{"mine/x.go:3:1: ours"}) {
		t.Errorf("staticcheck kept %q", got)
	}
}

// the anti-test: with no skip, every one of the files is linted.
func TestAntiLintWithoutSkipReadsEverything(t *testing.T) {
	t.Parallel()
	linter := described(t, config.Ruled("width", skipWidth))
	found := ranOn(t, linter, map[string]string{
		"vendored/README.md": tooWide, "README.md": tooWide,
	})
	want := []string{"README.md", "vendored/README.md"}
	if got := filesOf(found); !slices.Equal(got, want) {
		t.Errorf("findings in %q, want %q", got, want)
	}
}

// the anti-test: a skip wants exactly one path.
func TestAntiLintSkipWantsOnePath(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {""}, {"a", "b"}} {
		rule := config.Ruled("skip", args...)
		if _, err := lint.Describe([]config.Rule{rule}); err == nil {
			t.Errorf("skip %q described", args)
		}
	}
}
