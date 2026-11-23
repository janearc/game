package lint_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lint"
)

// widthFindings is the lines of the file the lint finds too wide, by
// number, with the rules given.
func widthFindings(
	t *testing.T, dir, name, body string, rules ...config.Rule,
) map[int]bool {
	t.Helper()
	openFile := os.FileMode(0o644)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), openFile); err != nil {
		t.Fatal(err)
	}
	found, err := described(t, rules...).Run(at(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	wide := map[int]bool{}
	for _, one := range found {
		if one.Rule() == "width" && one.File() == name {
			wide[lineOf(one)] = true
		}
	}
	return wide
}

func TestTabIsDescribed(t *testing.T) {
	narrow := strconv.Itoa(int(held(t, "tab-narrow")))
	if _, err := lint.Describe([]config.Rule{
		config.Ruled("tab", narrow)}); err != nil {
		t.Errorf("lint tab %s: %v", narrow, err)
	}
	for _, said := range []string{"wide", "0", "-2"} {
		if _, err := lint.Describe([]config.Rule{
			config.Ruled("tab", said)}); err == nil {
			t.Errorf("lint tab %s was taken", said)
		}
	}
	if _, err := lint.Describe([]config.Rule{
		config.Ruled("tab")}); err == nil {
		t.Error("lint tab with no number was taken")
	}
}

// a tab is measured as the config says, or as gofmt does when it says
// nothing, in code and in docs.
func TestATabIsMeasuredAtTheConfigsTabOrGofmts(t *testing.T) {
	deep := strings.Repeat("\t", int(held(t, "tab-depth")))
	run := strings.Repeat("x", int(held(t, "tab-code-run")))
	// the go line is a comment, so the parser takes it.
	marker := "//"
	line := deep + marker + run[len(marker):]
	wide := strconv.Itoa(int(held(t, "lint-width")))
	narrow := strconv.Itoa(int(held(t, "tab-narrow")))
	for _, name := range []string{"a.go", "a.md"} {
		body := "package a\n\nfunc f() {\n" + line + "\n}\n"
		if name == "a.md" {
			// a doc line led by a tab is an indented block, which is
			// left alone: the tabs go after a word.
			body = "# a\n\nx" + deep + run + "\n"
		}
		dir := t.TempDir()
		two := widthFindings(t, dir, name, body,
			config.Ruled("width", wide), config.Ruled("tab", narrow))
		dir = t.TempDir()
		gofmt := widthFindings(t, dir, name, body,
			config.Ruled("width", wide))
		if len(two) != count.Nothing || len(gofmt) != count.One {
			t.Errorf("%s: at tab %s %v; at gofmt's, %v", name, narrow,
				two, gofmt)
		}
	}
}

// a tab goes to the next column that is a multiple of the tab's width,
// whatever it is.
func TestWidthCountsRunesAndTabsToTheNextStop(t *testing.T) {
	text := rapid.StringMatching(`[a-zA-Z0-9 .,;:éß→]{0,40}`)
	most := int(held(t, "tab-most"))
	stops := rapid.IntRange(count.One, most)
	widths := rapid.IntRange(count.One, most*most)
	dir := t.TempDir()
	rapid.Check(t, func(draw *rapid.T) {
		line := text.Draw(draw, "line")
		stop := stops.Draw(draw, "tab")
		rule := widths.Draw(draw, "width")
		runes := utf8.RuneCountInString(line)
		tabbed := runes + stop - runes%stop
		body := "x\n" + line + "\n" + line + "\t\n"
		wide := widthFindings(t, dir, "doc.md", body,
			config.Ruled("width", strconv.Itoa(rule)),
			config.Ruled("tab", strconv.Itoa(stop)))
		plain := count.Next(count.One)
		withTab := count.Next(plain)
		if wide[plain] != (runes > rule) || wide[withTab] != (tabbed > rule) {
			draw.Fatalf("%q at width %d, tab %d: %d runes, %d with a "+
				"tab, found %v", line, rule, stop, runes, tabbed, wide)
		}
	})
}
