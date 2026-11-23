package main

import (
	"bytes"
	"strings"
	"testing"
)

// treesSaid is what game trees prints for a tree whose config has the
// dotfile lines and the .game lines.
func treesSaid(t *testing.T, dotfile, game []string) (string, string) {
	t.Helper()
	work := freshTree(t, "x", map[string]string{"a": "a\n"})
	cfg := loadedAs(t, "x", dotfile, game)
	var out bytes.Buffer
	if err := trees(work, cfg, &out); err != nil {
		t.Fatal(err)
	}
	return out.String(), cfg.Dotfile()
}

// dotBlocks is the blocks of a dotfile for the project and its members.
func dotBlocks(blocks ...[]string) []string {
	var lines []string
	for _, one := range blocks {
		lines = append(lines, one...)
	}
	return lines
}

// trees lists each member of the stack with its ref and the place it
// resolves to for dist and for road.
func TestTreesListsEachMember(t *testing.T) {
	t.Parallel()
	dotfile := dotBlocks(block("x", "host:x-road", "host:x-dist"),
		block("a", "host:a-road", "host:a-dist"),
		block("b", "host:b-road", "host:b-dist"))
	got, _ := treesSaid(t, dotfile, []string{"stack a main", "stack b v1"})
	want := strings.Join([]string{
		"road: host:x-road",
		"dist: host:x-dist",
		"member a main",
		"\tdist: host:a-dist",
		"\troad: host:a-road",
		"member b v1",
		"\tdist: host:b-dist",
		"\troad: host:b-road",
		"",
	}, "\n")
	if got != want {
		t.Errorf("members: said %q, want %q", got, want)
	}
}

// trees lists each include after the members, by the word include, with
// the place it resolves to: it is a stack's, and is read from there.
func TestTreesListsEachInclude(t *testing.T) {
	t.Parallel()
	dotfile := dotBlocks(block("x", "host:x-road", "host:x-dist"),
		block("a", "host:a-road", "host:a-dist"),
		block("tools", "host:t-road", "host:t-dist"))
	got, _ := treesSaid(t, dotfile, []string{"include tools v1",
		"stack a main"})
	want := strings.Join([]string{
		"road: host:x-road",
		"dist: host:x-dist",
		"member a main",
		"\tdist: host:a-dist",
		"\troad: host:a-road",
		"include tools v1",
		"\tdist: host:t-dist",
		"\troad: host:t-road",
		"",
	}, "\n")
	if got != want {
		t.Errorf("includes: said %q, want %q", got, want)
	}
}

// trees shows the refusal for a member whose block has a road and no
// dist, and still shows its road.
func TestTreesMemberWithoutDist(t *testing.T) {
	t.Parallel()
	dotfile := dotBlocks(block("x", "host:x-road", "host:x-dist"),
		block("celestial-data", "host:c-road", ""))
	got, dot := treesSaid(t, dotfile, []string{"stack celestial-data main"})
	want := strings.Join([]string{
		"road: host:x-road",
		"dist: host:x-dist",
		"member celestial-data main",
		"\tdist: no dist for celestial-data in " + dot,
		"\troad: host:c-road",
		"",
	}, "\n")
	if got != want {
		t.Errorf("no dist: said %q, want %q", got, want)
	}
}

// trees shows the refusal, for dist and for road, of a member that has
// no block at all.
func TestTreesMemberWithoutBlock(t *testing.T) {
	t.Parallel()
	dotfile := block("x", "host:x-road", "host:x-dist")
	got, dot := treesSaid(t, dotfile, []string{"stack ghost v2"})
	want := strings.Join([]string{
		"road: host:x-road",
		"dist: host:x-dist",
		"member ghost v2",
		"\tdist: no dist for ghost in " + dot,
		"\troad: no road for ghost in " + dot,
		"",
	}, "\n")
	if got != want {
		t.Errorf("no block: said %q, want %q", got, want)
	}
}

// trees prints just the project's road and dist when the .game has no
// stack lines, as it always has.
func TestTreesWithoutStackIsUnchanged(t *testing.T) {
	t.Parallel()
	dotfile := dotBlocks(block("x", "host:x-road", "host:x-dist"),
		block("a", "host:a-road", "host:a-dist"))
	got, _ := treesSaid(t, dotfile, nil)
	want := "road: host:x-road\ndist: host:x-dist\n"
	if got != want {
		t.Errorf("no stack: said %q, want %q", got, want)
	}
}
