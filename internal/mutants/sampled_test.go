package mutants_test

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/mutants"
)

// alone is a run of one worker, so which mutants a sample runs is the
// draw's to say and not the clock's. Contained Go commands honor the test
// runner's processor limit when one was set.
func alone(t *testing.T) mutants.Options {
	t.Helper()
	timeout := secondsHeld(t, "test-timeout-seconds")
	return mutants.Ask(count.One, timeout).Holding(os.Getenv("GOMAXPROCS")).Nowed(time.Now).
		QuietAfter(quiet).Writing(mutants.Disk())
}

// seedHeld is a seed the tests are held to.
func seedHeld(t *testing.T, name string) uint64 {
	t.Helper()
	return uint64(held(t, name))
}

// sampleOf is the run of these options over tiny, with no .mutants.
func sampleOf(t *testing.T, opts mutants.Options) mutants.Report {
	t.Helper()
	report, err := runBefore(t, context.Background(), fixture(t, ""), opts)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// stubSampleGo lets sampling and stop decisions exercise the real runner
// without rebuilding the Go standard library for each fixture. The census
// comparison below still exercises the real toolchain.
func stubSampleGo(t *testing.T) {
	t.Helper()
	stub := stubGo(t)
	if err := os.WriteFile(filepath.Join(stub.dir, "no-warm"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// stoppedFor is the reason the whole run's line gives, or "" when there
// is no such line.
func stoppedFor(report mutants.Report) string {
	lines := report.Sample()
	if count.None(len(lines)) {
		return ""
	}
	whole := lines[count.Last(len(lines))]
	if !strings.HasPrefix(whole, "sample: the run: ") {
		return ""
	}
	_, why, _ := strings.Cut(whole, "stopped: ")
	why, _, _ = strings.Cut(why, ",")
	return why
}

// scored is how many of a report's outcomes count in the score.
func scored(report mutants.Report) int {
	counts := countsOf(report)
	return counts["killed"] + counts["survived"]
}

// TestASampleIsTheSameRunAgainWithItsSeed: two samples from one seed run
// the same mutants to the same ends, and say the same lines.
func TestASampleIsTheSameRunAgainWithItsSeed(t *testing.T) {
	stubSampleGo(t)
	seed := seedHeld(t, "sample-seed")
	wide := held(t, "sample-wide-points")
	first := sampleOf(t, alone(t).Sampling(seed, wide))
	again := sampleOf(t, alone(t).Sampling(seed, wide))
	if !slices.Equal(first.Lines(), again.Lines()) ||
		!slices.Equal(first.Sample(), again.Sample()) {
		t.Errorf("one seed, two runs:\n%v\n%v\n%v\n%v", first.Lines(),
			again.Lines(), first.Sample(), again.Sample())
	}
}

// TestAnotherSeedIsAnotherRun is the anti-test: another seed draws
// another order, and the sample stops on other mutants.
func TestAnotherSeedIsAnotherRun(t *testing.T) {
	stubSampleGo(t)
	wide := held(t, "sample-wide-points")
	one := sampleOf(t, alone(t).Sampling(seedHeld(t, "sample-seed"), wide))
	other := sampleOf(t,
		alone(t).Sampling(seedHeld(t, "sample-other-seed"), wide))
	if slices.Equal(one.Lines(), other.Lines()) {
		t.Errorf("two seeds ran the same mutants:\n%v", one.Lines())
	}
}

// TestAWideIntervalStopsAtTheFirstScore: an interval a hundred points
// either way holds any score, so the sample stops for it after the first
// mutant that is killed or survives.
func TestAWideIntervalStopsAtTheFirstScore(t *testing.T) {
	stubSampleGo(t)
	seed := seedHeld(t, "sample-seed")
	report := sampleOf(t,
		alone(t).Sampling(seed, held(t, "sample-wide-points")))
	if scored(report) != count.One || stoppedFor(report) != "interval" {
		t.Errorf("counts %v, said %v", countsOf(report), report.Sample())
	}
}

// TestANarrowIntervalRunsEveryMutant is the anti-test: an interval no
// partial run meets runs every mutant, and stops for that.
func TestANarrowIntervalRunsEveryMutant(t *testing.T) {
	stubSampleGo(t)
	seed := seedHeld(t, "sample-seed")
	report := sampleOf(t,
		alone(t).Sampling(seed, held(t, "sample-narrow-points")))
	if len(report.Outcomes()) != len(tinyNames) ||
		stoppedFor(report) != "every mutant" {
		t.Errorf("counts %v, said %v", countsOf(report), report.Sample())
	}
}

// TestABudgetOfNothingStopsForTheBudget: with nothing to spend, the
// sample stops at the first check, after the one mutant it started.
func TestABudgetOfNothingStopsForTheBudget(t *testing.T) {
	stubSampleGo(t)
	seed := seedHeld(t, "sample-seed")
	var nothing time.Duration
	asked := alone(t).Sampling(seed, held(t, "sample-narrow-points"))
	report := sampleOf(t, asked.Spending(nothing))
	if len(report.Outcomes()) != count.One ||
		stoppedFor(report) != "budget" {
		t.Errorf("counts %v, said %v", countsOf(report), report.Sample())
	}
}

// TestABudgetNotSpentDoesNotStop is the anti-test: a budget the run
// does not reach stops nothing, and the sample runs every mutant.
func TestABudgetNotSpentDoesNotStop(t *testing.T) {
	stubSampleGo(t)
	seed := seedHeld(t, "sample-seed")
	asked := alone(t).Sampling(seed, held(t, "sample-narrow-points"))
	report := sampleOf(t, asked.Spending(time.Hour))
	if len(report.Outcomes()) != len(tinyNames) ||
		stoppedFor(report) != "every mutant" {
		t.Errorf("counts %v, said %v", countsOf(report), report.Sample())
	}
}

// TestASampleOfEveryMutantIsTheCensus: a sample that runs every mutant
// counts what the census counts, .mutants and all, at the workers the
// census has, and its lines say so.
func TestASampleOfEveryMutantIsTheCensus(t *testing.T) {
	t.Parallel()
	root := fixture(t, tinyEquivalents)
	census, err := runBefore(t, context.Background(), root, quick(t))
	if err != nil {
		t.Fatal(err)
	}
	seed := seedHeld(t, "sample-seed")
	asked := quick(t).Sampling(seed, held(t, "sample-narrow-points"))
	sample, err := runBefore(t, context.Background(), root, asked)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(countsOf(census), countsOf(sample)) ||
		stoppedFor(sample) != "every mutant" {
		t.Errorf("census %v, sample %v, said %v", countsOf(census),
			countsOf(sample), sample.Sample())
	}
	if !slices.Equal(census.Stale(), sample.Stale()) {
		t.Errorf("stale: census %v, sample %v", census.Stale(),
			sample.Stale())
	}
	for _, line := range sample.Sample() {
		every := fmt.Sprintf("%d of %d run", len(tinyNames), len(tinyNames))
		if !strings.Contains(line, every) {
			t.Errorf("a line of every mutant: %q", line)
		}
	}
}

// TestACensusSaysNoSample is the anti-test: the census has no estimate
// lines, and says nothing of a sample when it starts.
func TestACensusSaysNoSample(t *testing.T) {
	stubSampleGo(t)
	said := &heard{}
	report := sampleOf(t, alone(t).Telling(said.tell))
	if count.Positive(len(report.Sample())) ||
		strings.Contains(strings.Join(said.lines, "\n"), "sample") {
		t.Errorf("a census said %v and %v", report.Sample(), said.lines)
	}
}

// TestASampleSaysItsSeedWhenItStarts: the first words of a sample name
// the seed, so a seed taken from the clock can be given back.
func TestASampleSaysItsSeedWhenItStarts(t *testing.T) {
	stubSampleGo(t)
	said := &heard{}
	seed := seedHeld(t, "sample-seed")
	wide := held(t, "sample-wide-points")
	sampleOf(t, alone(t).Sampling(seed, wide).Telling(said.tell))
	if !strings.Contains(strings.Join(said.lines, "\n"),
		fmt.Sprintf(", a sample from seed %d", seed)) {
		t.Errorf("a sample said %v", said.lines)
	}
}

// TestACensusRunScoresItsPackage: a census of tiny scores its one
// package exactly, the survivors .mutants lets by outside the score.
func TestACensusRunScoresItsPackage(t *testing.T) {
	t.Parallel()
	report, err := runQuick(t, fixture(t, tinyEquivalents))
	if err != nil {
		t.Fatal(err)
	}
	scores := report.Scores()
	if len(scores) != count.One {
		t.Fatalf("scores %+v", scores)
	}
	made := scores[count.First].Estimate()
	killed := int(held(t, "tiny-killed"))
	survived := int(held(t, "tiny-survived"))
	if scores[count.First].Dir() != "." || made.Killed != killed ||
		made.Survived != survived || made.Run != len(tinyNames) ||
		made.Low != made.High || scores[count.First].Sampled() {
		t.Errorf("score %+v", scores[count.First])
	}
}

// TestABenchScoresNothing is the anti-test: a bench runs no mutant, so
// it has no score.
func TestABenchScoresNothing(t *testing.T) {
	t.Parallel()
	bench, err := runBefore(t, context.Background(),
		fixture(t, tinyEquivalents), quick(t).Benchmarking())
	if err != nil {
		t.Fatal(err)
	}
	if count.Positive(len(bench.Scores())) {
		t.Errorf("bench %+v", bench.Scores())
	}
}

// twoFixtures is tiny with a copy of it as a second package, sub, so a
// run has two packages to draw from.
func twoFixtures(t *testing.T) string {
	t.Helper()
	root := fixture(t, "")
	for _, name := range []string{"tiny.go", "tiny_test.go"} {
		body, err := os.ReadFile(filepath.Join(tiny, name))
		if err != nil {
			t.Fatal(err)
		}
		renamed := strings.Replace(string(body), "package tiny",
			"package sub", count.One)
		write(t, root, filepath.Join("sub", name), renamed)
	}
	return root
}

// samplesOf is the sample of these options over twoFixtures.
func samplesOf(t *testing.T, opts mutants.Options) mutants.Report {
	t.Helper()
	report, err := runBefore(t, context.Background(), twoFixtures(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// TestOneDrawStopsTheRunOnItsInterval: with --whole an interval any
// first score is within stops the whole run after its first scored
// mutant, and each package's line says it was not stopped on.
func TestOneDrawStopsTheRunOnItsInterval(t *testing.T) {
	stubSampleGo(t)
	seed := seedHeld(t, "sample-seed")
	wide := held(t, "sample-wide-points")
	report := samplesOf(t, alone(t).Sampling(seed, wide).Whole())
	lines := report.Sample()
	if scored(report) != count.One || stoppedFor(report) != "interval" ||
		len(lines) != len([]string{".", "sub", "the run"}) {
		t.Fatalf("counts %v, said %v", countsOf(report), lines)
	}
	for _, line := range lines[:count.Last(len(lines))] {
		if !strings.Contains(line, "not stopped on") {
			t.Errorf("a package's line: %q", line)
		}
	}
}

// TestEachPackageStopsOnItsOwnInterval is the anti-test: without
// --whole the same interval stops each package after its own first
// score, so two are scored.
func TestEachPackageStopsOnItsOwnInterval(t *testing.T) {
	stubSampleGo(t)
	seed := seedHeld(t, "sample-seed")
	wide := held(t, "sample-wide-points")
	report := samplesOf(t, alone(t).Sampling(seed, wide))
	if scored(report) != len([]string{".", "sub"}) ||
		strings.Contains(strings.Join(report.Sample(), "\n"),
			"not stopped on") {
		t.Errorf("counts %v, said %v", countsOf(report), report.Sample())
	}
}
