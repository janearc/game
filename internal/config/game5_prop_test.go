package config_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// failer is what writing a drawn repository needs of its test.
type failer interface {
	Helper()
	Fatal(args ...any)
}

// put writes text at path, making its directory.
func put(t failer, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// drawnLine is one list key's line, drawn: the key and the rest. a
// stack line's member is one no earlier line took, noted in taken: a
// name is in the stack once, and a second is refused.
func drawnLine(t *rapid.T, taken map[string]bool) (key, rest string) {
	key = rapid.SampledFrom([]string{
		"omit", "exclude", "lint", "needs", "stack",
	}).Draw(t, "key")
	word := plainWord.Draw(t, "word")
	switch key {
	case "lint":
		return key, "words " + word
	case "needs":
		return key, strings.ToUpper(word[:count.One]) + " for " + word
	case "stack":
		untaken := rapid.StringMatching(`[a-z][a-z0-9]{0,7}`).Filter(
			func(member string) bool { return !taken[member] })
		member := untaken.Draw(t, "member")
		taken[member] = true
		return key, member + " main"
	}
	return key, word
}

// splitProperty is the property that a .game and the .game5 made by
// splitting it one line to a file read as the same config.
type splitProperty struct {
	base      string
	mostLines int
}

// check is the property as rapid runs it.
func (prop splitProperty) check(t *rapid.T) {
	whole, err := os.MkdirTemp(prop.base, "whole")
	if err != nil {
		t.Fatal(err)
	}
	split, err := os.MkdirTemp(prop.base, "split")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(whole)
	defer os.RemoveAll(split)
	name := plainWord.Draw(t, "name")
	checks := rapid.IntRange(count.One, prop.mostLines).Draw(t, "checks")
	lines := []string{"name " + name, "rapid checks " + strconv.Itoa(checks)}
	put(t, filepath.Join(split, ".game5", "project.game"),
		strings.Join(lines, "\n")+"\n")
	taken := map[string]bool{}
	for i := range rapid.IntRange(count.Nothing, prop.mostLines).Draw(t, "lines") {
		key, rest := drawnLine(t, taken)
		lines = append(lines, key+" "+rest)
		folder, _ := config.FolderFor(key)
		put(t, filepath.Join(split, ".game5", folder,
			fmt.Sprintf("f%03d.game", i)), rest+"\n")
	}
	put(t, filepath.Join(whole, ".game"), strings.Join(lines, "\n")+"\n")
	prop.same(t, whole, split)
}

// same loads both repositories and holds them to the same config.
func (prop splitProperty) same(t *rapid.T, whole, split string) {
	one, err := config.Load(prop.base, prop.base, whole)
	if err != nil {
		t.Fatal(err)
	}
	other, err := config.Load(prop.base, prop.base, split)
	if err != nil {
		t.Fatal(err)
	}
	if dumped(one) != dumped(other) || one.Named() != other.Named() ||
		other.Warnings() != nil {
		t.Fatalf(".game read as\n%s\n.game5 as\n%s\nwarned %v",
			dumped(one), dumped(other), other.Warnings())
	}
}

// a .game and the .game5 made by splitting it one line to a file read as
// the same config.
func TestGame5SplitReadsAsTheWhole(t *testing.T) {
	prop := splitProperty{
		base:      t.TempDir(),
		mostLines: int(held(t, "game5-drawn-most-lines")),
	}
	rapid.Check(t, prop.check)
}

// gatherProperty is the property that the order of omit's files changes
// only the order of what is gathered, never what.
type gatherProperty struct {
	base     string
	mostOmit int
}

// check is the property as rapid runs it.
func (prop gatherProperty) check(t *rapid.T) {
	repo, err := os.MkdirTemp(prop.base, "repo")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(repo)
	omits := rapid.SliceOfNDistinct(plainWord, count.One, prop.mostOmit,
		same).Draw(t, "omits")
	files := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{1,8}`),
		len(omits), len(omits), same).Draw(t, "files")
	for i, omit := range omits {
		put(t, filepath.Join(repo, ".game5", "omissions",
			files[i]+".game"), omit+"\n")
	}
	cfg, err := config.Load(prop.base, prop.base, repo)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(slices.Values(cfg.Omit()))
	if !slices.Equal(got, slices.Sorted(slices.Values(omits))) {
		t.Fatalf("gathered %v from %v in %v", got, omits, files)
	}
}

// the order of omit's files changes only the order of what is gathered.
func TestGame5FileOrderKeepsTheSet(t *testing.T) {
	prop := gatherProperty{
		base:     t.TempDir(),
		mostOmit: int(held(t, "game5-drawn-most-omits")),
	}
	rapid.Check(t, prop.check)
}
