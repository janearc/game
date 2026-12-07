package main

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/count"
)

// A report lists the least run first, then the total, and passes only
// when every file is at 100%.
func TestReportListsTheLeastRunFirst(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	// a profile is how the files' counts are written: statements, then
	// whether a block ran
	files, perr := goCovered("mode: set\n" +
		"b.c:1.1,2.2 4 1\n" +
		"a.c:1.1,2.2 8 1\na.c:3.1,4.2 2 0\n" +
		"c.c:1.1,2.2 0 0\n")
	if perr != nil {
		t.Fatal(perr)
	}
	err := report(files, &out)
	want := "  80.0%  a.c (8 of 10)\n 100.0%  b.c (4 of 4)\n" +
		" 100.0%  c.c (0 of 0)\n  85.7%  total (12 of 14)\n"
	if !errors.Is(err, errNotFull) || !strings.Contains(err.Error(),
		"1 below") || out.String() != want {
		t.Errorf("err %v, said\n%s", err, out.String())
	}
	out.Reset()
	whole, perr := goCovered("mode: set\na.c:1.1,2.2 3 1\n")
	if perr != nil {
		t.Fatal(perr)
	}
	if err := report(whole, &out); err != nil {
		t.Errorf("all at 100%%: %v", err)
	}
}

// anti-test: a report with nothing in it is refused, not passed.
func TestReportRefusesNothingMeasured(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := report(nil, &out); !errors.Is(err, errNothingCovered) {
		t.Errorf("nothing: %v", err)
	}
}

// Whatever the files, the total is their sums, and the report passes just
// when none ran less than it could.
func TestReportTotalsWhatItWasGiven(t *testing.T) {
	t.Parallel()
	prop := totalsProperty{
		mostFiles:      countHeld(t, "drawn-most-files"),
		mostStatements: countHeld(t, "drawn-most-statements"),
	}
	rapid.Check(t, prop.check)
}

// wholePercent is all of a file run, as a percentage has defined it.
const wholePercent = 100

// totalsProperty is the property that whatever the files, the total is
// their sums, and the report passes just when none ran less than it
// could.
type totalsProperty struct {
	mostFiles      int
	mostStatements int
}

// check is the property as rapid runs it.
func (prop totalsProperty) check(t *rapid.T) {
	many := rapid.IntRange(count.One, prop.mostFiles).Draw(t, "files")
	files := make([]covered, many)
	var statements, ran int
	full := true
	for place := range files {
		has := rapid.IntRange(count.Nothing, prop.mostStatements).
			Draw(t, "count")
		runs := rapid.IntRange(count.Nothing, has).Draw(t, "ran")
		name := strings.Repeat("f", count.Next(place)) + ".c"
		files[place] = covered{path: name, count: has, ran: runs}
		statements, ran = statements+has, ran+runs
		full = full && runs == has
	}
	var out bytes.Buffer
	err := report(files, &out)
	total := covered{count: statements, ran: ran}
	said := "total (" + strconv.Itoa(ran) + " of " +
		strconv.Itoa(statements) + ")"
	percent := total.percent()
	if (err == nil) != full || !strings.Contains(out.String(), said) ||
		percent < count.Nothing || percent > wholePercent {
		t.Fatalf("files %+v: err %v, said %s", files, err, out.String())
	}
}

// A Go profile's blocks are summed by file; a block listed twice counts
// once, run if either says so.
func TestGoCoveredSumsEachFile(t *testing.T) {
	t.Parallel()
	files, err := goCovered("mode: set\n" +
		"x/a.go:1.1,2.2 3 1\nx/a.go:3.1,4.2 2 0\nx/b.go:1.1,2.2 4 0\n" +
		"x/b.go:1.1,2.2 4 1\n")
	var out bytes.Buffer
	_ = report(files, &out)
	for _, want := range []string{"x/a.go (3 of 5)", "x/b.go (4 of 4)"} {
		if err != nil || !strings.Contains(out.String(), want) {
			t.Errorf("files %+v, err %v: no %q in\n%s", files, err, want,
				out.String())
		}
	}
}

// anti-test: a line that is not a profile line is refused.
func TestGoCoveredRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	for _, profile := range []string{"no colon here\n", "x/a.go:1.1 3\n",
		"x/a.go:1.1,2.2 three 1\n"} {
		if _, err := goCovered(profile); !errors.Is(err, errProfile) {
			t.Errorf("%q: %v", profile, err)
		}
	}
}

func goCovered(text string) ([]covered, error) { return readCoverage(strings.NewReader(text)) }

func TestConflictingBlockCountsRefuseCoverage(t *testing.T) {
	_, err := goCovered("mode: set\nm/p.go:1.1,1.5 3 1\nm/p.go:1.1,1.5 1 0\n")
	if !errors.Is(err, errProfile) {
		t.Fatalf("conflicting block counts: %v", err)
	}
}
