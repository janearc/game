package mutants

import (
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// progressSaid is the line a run says when this many of its mutants are
// done in a minute, with these options.
func progressSaid(asked Options, finished, total int) string {
	var said []string
	start := time.Unix(count.Nothing, count.Nothing)
	asked = asked.QuietAfter(time.Hour).Nowed(func() time.Time { return start.Add(time.Minute) }).
		Telling(func(line string) { said = append(said, line) })
	far := &progress{opts: asked, total: total, finished: finished,
		counts: map[string]int{}, start: start,
		tick: time.NewTicker(time.Hour)}
	defer far.tick.Stop()
	far.report()
	return strings.Join(said, "\n")
}

// TestASampleSaysAtMostHowMuchIsLeft: a sample may stop before every
// mutant runs, so its estimate of the time left is at most that.
func TestASampleSaysAtMostHowMuchIsLeft(t *testing.T) {
	asked := Options{}.Sampling(count.One, sample.DefaultHalfWidth)
	said := progressSaid(asked, count.One, len(twoPackages()))
	if !strings.Contains(said, "; 1m00s so far, at most 2m00s left") ||
		strings.Contains(said, "about") {
		t.Errorf("said %q", said)
	}
}

// TestACensusSaysAboutHowMuchIsLeft is the anti-test: a census runs
// every mutant, and its estimate is about the time left.
func TestACensusSaysAboutHowMuchIsLeft(t *testing.T) {
	said := progressSaid(Options{}, count.One, len(twoPackages()))
	if !strings.Contains(said, "; 1m00s so far, about 2m00s left") ||
		strings.Contains(said, "at most") {
		t.Errorf("said %q", said)
	}
}

// TestAReportThatWasNotRunNamesMutantsForAStaleLine: a report made
// without a run knows no file for a stale name, and says .mutants, as
// the line always did.
func TestAReportThatWasNotRunNamesMutantsForAStaleLine(t *testing.T) {
	found := NewReport(nil, nil, nil, []string{"old"}, nil)
	if found.StaleIn("old") != rootFile {
		t.Errorf("from %q", found.StaleIn("old"))
	}
	found.staleIn = map[string]string{"old": besideA}
	if found.StaleIn("old") != besideA {
		t.Errorf("from %q", found.StaleIn("old"))
	}
}
