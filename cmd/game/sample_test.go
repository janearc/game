package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/mutants"
	"github.com/janearc/game/internal/sample"
)

// askedOf is the options game mutants makes of these words, or why it
// refuses them.
func askedOf(t *testing.T, args ...string) (string, error) {
	t.Helper()
	told, err := mutantsAsked(mustCall(t, "mutants", args))
	if err != nil {
		return "", err
	}
	opts, err := askedFor(told)
	return opts.String(), err
}

// a sample beside --again, or beside --bench, is refused with what to
// do instead.
func TestMutantsRefusesASampleBesideAgainOrBench(t *testing.T) {
	t.Parallel()
	for want, args := range map[string][]string{
		"run --again alone": {"--sample", "--again", "r.txt"},
		"run --bench alone": {"--sample", "--bench"},
	} {
		if _, err := askedOf(t, args...); err == nil ||
			!strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// the anti-test: a sample alone is taken, at the default interval, and
// says it is a sample.
func TestMutantsTakesASampleAlone(t *testing.T) {
	t.Parallel()
	said, err := askedOf(t, "--sample", "--seed", "7")
	told, _ := mutantsAsked(mustCall(t, "mutants", []string{"--sample"}))
	if err != nil || !strings.Contains(said, ", a sample from seed 7") ||
		told.sampled.within != sample.DefaultHalfWidth {
		t.Errorf("%q %v, within %v", said, err, told.sampled.within)
	}
}

// what shapes a sample is refused without one: there is none to shape.
func TestMutantsRefusesWhatShapesASampleWithoutOne(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--seed", "7"}, {"--within", "2"},
		{"--budget", "60"}, {"--whole"}} {
		if _, err := askedOf(t, args...); err == nil ||
			!strings.Contains(err.Error(), "add --sample") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// the anti-test: with --sample beside them they are taken.
func TestMutantsTakesWhatShapesASample(t *testing.T) {
	t.Parallel()
	said, err := askedOf(t, "--sample", "--seed", "7", "--within", "2",
		"--budget", "0", "--whole")
	if err != nil || !strings.Contains(said, "seed 7") ||
		!strings.HasSuffix(said, ", the whole run as one draw") {
		t.Errorf("%q %v", said, err)
	}
}

// a number that is none, a budget below nothing and an interval of no
// width are refused, and the flag is named.
func TestMutantsRefusesASampleNumberThatIsNone(t *testing.T) {
	t.Parallel()
	for want, args := range map[string][]string{
		"--within wants": {"--within", "0"},
		"--within want":  {"--within", "wide"},
		"--budget wants": {"--budget=-1"},
		"--budget want":  {"--budget", "long"},
		"--seed wants":   {"--seed", "seven"},
	} {
		_, err := mutantsAsked(mustCall(t, "mutants", args))
		if err == nil || !strings.Contains(err.Error(), want[:8]) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// a seed not given is taken from the clock, and said; one given is the
// one used.
func TestASeedNotGivenIsTheClocks(t *testing.T) {
	t.Parallel()
	told, err := mutantsAsked(mustCall(t, "mutants", []string{"--sample"}))
	if err != nil {
		t.Fatal(err)
	}
	nanos := int64(held(t, "clock-seed"))
	clock := func() time.Time { return time.Unix(count.Nothing, nanos) }
	only := mutants.Ask(count.One, time.Second)
	opts := sampleOptions(only, told, clock)
	want := fmt.Sprintf(", a sample from seed %d", nanos)
	if !strings.HasSuffix(opts.String(), want) {
		t.Errorf("%q, want %q", opts.String(), want)
	}
	told.sampled.seed, told.sampled.seeded = count.One, true
	opts = sampleOptions(only, told, clock)
	if !strings.HasSuffix(opts.String(), ", a sample from seed 1") {
		t.Errorf("a seed given: %q", opts.String())
	}
}

// checkSampleOutput holds the stdout and report assertions on a sampled run.
func checkSampleOutput(t *testing.T, said, report string) {
	t.Helper()
	tally := strings.Index(said, "mutants: ")
	line := strings.Index(said, "sample: the run: ")
	if tally < count.Nothing || line < tally ||
		!strings.Contains(said, "sample: .: ") {
		t.Errorf("said:\n%s", said)
	}
	written, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(written), "sample: .: ") {
		t.Errorf("wrote %q", written)
	}
	for _, start := range []string{"sample: .: ", "sample: the run: "} {
		if strings.Count(said, start) != count.One ||
			strings.Count(string(written), start) != count.One {
			t.Errorf("%q not once:\nsaid:\n%s\nwrote:\n%s", start,
				said, written)
		}
	}
}

// a reasons file beside a source that is gone is warned of, and the
// warning does not fail the bench.
func TestMutantsSaysWhatReadingTheReasonsWarned(t *testing.T) {
	t.Parallel()
	tiny := tinyTree(t)
	beside := filepath.Join(tiny, ".game5", "testing", "mutants")
	if err := os.MkdirAll(beside, 0o755); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(beside, "gone.game")
	if err := os.WriteFile(gone, []byte("F: a => b :: why\n"),
		ownerWrites); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := argsMutate(t, repoAt(tiny), []string{"--bench"}, &out)
	if err != nil || !strings.Contains(out.String(),
		"warning: .game5/testing/mutants/gone.game: gone.go is gone") {
		t.Errorf("%v, said:\n%s", err, out.String())
	}
}
