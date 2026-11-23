package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
)

// sourcesRuns is a .game with two runs whose names begin with sources,
// and one that does not.
var sourcesRuns = []string{
	"run sources-fetch :: true",
	"run sources-verify :: true",
	"run films :: true",
}

// a word that is a run's whole name, or the words of one joined with
// dashes, means that run alone.
func TestMatchingAnExactName(t *testing.T) {
	t.Parallel()
	runs := gamed(t, sourcesRuns...).Runs()
	for _, words := range [][]string{
		{"sources-verify"}, {"sources", "verify"},
		{"sources", "verify", "now"},
	} {
		got := matching(words, runs)
		if !slices.Equal(got, []string{"sources-verify"}) {
			t.Errorf("%q: %v", words, got)
		}
	}
}

// a word that begins hyphenated run names means each of them, in the
// order the .game says them.
func TestMatchingThePrefixOfAName(t *testing.T) {
	t.Parallel()
	runs := gamed(t, sourcesRuns...).Runs()
	got := matching([]string{"sources", "check"}, runs)
	want := []string{"sources-fetch", "sources-verify"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// the anti-test: a word that is no run and begins none means nothing; a
// run's name cut short, or begun without the dash, is no match.
func TestAntiMatchingNothing(t *testing.T) {
	t.Parallel()
	runs := gamed(t, sourcesRuns...).Runs()
	for _, words := range [][]string{
		{"nonsuch"}, {"source"}, {"sources-f"}, {"film"},
	} {
		if got := matching(words, runs); count.Positive(len(got)) {
			t.Errorf("%q matched %v", words, got)
		}
	}
}

// meanIn is what meant says for a tree whose .game has the runs, when
// game was called as /opt/bin/game5 with the words and exited with code.
func meanIn(t *testing.T, code int, words ...string) string {
	t.Helper()
	tree := t.TempDir()
	write(t, filepath.Join(tree, ".game"),
		strings.Join(sourcesRuns, "\n")+"\n")
	home := t.TempDir()
	called := calledAs{name: "/opt/bin/game5", args: words, dir: tree,
		whose: home, home: home}
	var errs bytes.Buffer
	called.meant(code, &errs)
	return errs.String()
}

// the line names game as it was called, and each run it may mean.
func TestMeantSaysTheRun(t *testing.T) {
	t.Parallel()
	exact := meanIn(t, exitUsage, "sources-fetch")
	if exact != "did you mean `game5 run sources-fetch`?\n" {
		t.Errorf("exact: %q", exact)
	}
	prefix := meanIn(t, exitUsage, "sources", "--", "x")
	want := "did you mean `game5 run sources-fetch` or " +
		"`game5 run sources-verify`?\n"
	if prefix != want {
		t.Errorf("prefix: %q", prefix)
	}
}

// the anti-test: meant says nothing for a word that matches no run, for
// a verb, for a flag first, or when game did not refuse the usage.
func TestAntiMeantSaysNothing(t *testing.T) {
	t.Parallel()
	for _, each := range []struct {
		code  int
		words []string
	}{
		{exitUsage, []string{"nonsuch"}},
		{exitUsage, []string{"check"}},
		{exitUsage, []string{"--dry-run", "sources"}},
		{exitUsage, nil},
		{exitFailed, []string{"sources-fetch"}},
		{exitOK, []string{"sources-fetch"}},
	} {
		if said := meanIn(t, each.code, each.words...); said != "" {
			t.Errorf("%d %q: said %q", each.code, each.words, said)
		}
	}
}

// through the real command path, the line follows pzm's refusal and the
// exit status is the one a word with no match gets.
func TestMeantThroughGame(t *testing.T) {
	t.Parallel()
	tree := t.TempDir()
	write(t, filepath.Join(tree, ".game"),
		strings.Join(sourcesRuns, "\n")+"\n")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got := ranGame(t, tree, "sources-fetch")
	none := ranGame(t, tree, "nonsuch")
	want := "did you mean `" + filepath.Base(self) +
		" run sources-fetch`?\n"
	if got.code != none.code || got.code == exitOK ||
		!strings.Contains(got.errs, "there is no verb sources-fetch") ||
		!strings.HasSuffix(got.errs, want) {
		t.Errorf("exit %d (no match %d), said %q", got.code, none.code,
			got.errs)
	}
	if strings.Contains(none.errs, "did you mean") {
		t.Errorf("no match said %q", none.errs)
	}
}
