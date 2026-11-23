package sample_test

import (
	"math"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// the simulation's size: populations per case, and draws from each.
// twenty of a hundred is the brief's two thousand draws, defined so.
const (
	populations  = 20
	drawsEach    = 100
	functions    = 250
	outsideShare = 0.15
	// least is the share of draws whose interval must hold the census
	// score, as the brief defined it.
	least = 0.93
)

// cases is the census scores the interval is tried at, as fractions.
var cases = []float64{0.994, 0.95, 0.80, 0.50}

// measuredRun is the mean count of mutants run before the stop, at each
// score, as TestTheIntervalHoldsWhatItSays measured it on 2026-11-13:
// 96.3, 193.7, 2,068.1 and 2,725.6 of 3,921. a stop at five points
// leaves every half-width near five, so the cost is where a wider
// interval shows: it runs longer to come down to five.
var measuredRun = map[float64]float64{
	0.994: 96.3, 0.95: 193.7, 0.80: 2068.1, 0.50: 2725.6,
}

// censusRun is the same mean on populations shaped like the measured
// package, as TestACensusLikeOursHoldsAndSaves measured it: 94.5 of
// 3,333.
const censusRun = 94.5

// slack is how far over its measured mean a mean run may come, as a
// share: room for floating point that rounds otherwise on another
// machine, and no more. defined so.
const slack = 0.03

// costly is whether a mean run is over its measured mean and the slack.
func costly(got tried, measured float64) bool {
	return got.meanRun() > measured*(1+slack)
}

// tried is what came of many draws: how many there were, how many
// intervals held the census score, and the sums of half-widths and of
// mutants run.
type tried struct {
	draws, held int
	widths      float64
	run, total  int
}

// coverage is the share of draws whose interval held the census score.
func (got tried) coverage() float64 {
	return float64(got.held) / float64(got.draws)
}

// meanWidth is the mean half-width, in points.
func (got tried) meanWidth() float64 {
	return got.widths / float64(got.draws)
}

// meanRun is the mean count of mutants run before the stop.
func (got tried) meanRun() float64 {
	return float64(got.run) / float64(got.draws)
}

// interval is a way to make an interval from a draw: the low and high
// it gives, in percent, and whether it has anything to say yet.
type interval func(made sample.Estimate) (float64, float64, bool)

// ours is the package's own interval.
func ours(made sample.Estimate) (float64, float64, bool) {
	return made.Low, made.High,
		count.Positive(made.Killed + made.Survived)
}

// naive is the interval that takes mutants as independent draws: the
// plain share killed, and a Wilson interval over the mutants counted.
// it is written out here, apart from the package, on purpose.
func naive(made sample.Estimate) (float64, float64, bool) {
	counted := float64(made.Killed + made.Survived)
	if !(counted > count.Nothing) {
		return count.Nothing, 100, false
	}
	const z = 1.959963984540054
	share := float64(made.Killed) / counted
	squared := z * z / counted
	centre := (share + squared/2) / (1 + squared)
	reach := z / (1 + squared) *
		math.Sqrt(share*(1-share)/counted+squared/(4*counted))
	return math.Max(centre-reach, 0) * 100,
		math.Min(centre+reach, 1) * 100, true
}

// try runs each draw of the population from the front of its order,
// stopping where an interval of the given kind is five points wide or
// every mutant has run, and counts how often it held the census score.
func try(t *testing.T, made clustered, seeds []uint64, kind interval,
	got *tried) {
	t.Helper()
	population, err := sample.New(made.mutants)
	if err != nil {
		t.Fatal(err)
	}
	truth := made.truth()
	for _, seed := range seeds {
		draw := population.Draw(seed)
		low, high := float64(count.Nothing), float64(100)
		run := count.Nothing
		for _, id := range draw.Order() {
			if err := draw.Record(id, made.fates[id]); err != nil {
				t.Fatal(err)
			}
			run++
			var known bool
			low, high, known = kind(draw.Estimate())
			if known && (high-low)/2 <= sample.DefaultHalfWidth {
				break
			}
		}
		got.draws++
		if low <= truth && truth <= high {
			got.held++
		}
		got.widths += (high - low) / 2
		got.run += run
		got.total += population.Total()
	}
}

// seedsFrom is n seeds, starting at first.
func seedsFrom(first uint64, n int) []uint64 {
	seeds := make([]uint64, n)
	for at := range seeds {
		seeds[at] = first + uint64(at)
	}
	return seeds
}

// across tries an interval on populations of each case.
func across(t *testing.T, kind interval, each int) map[float64]tried {
	t.Helper()
	found := map[float64]tried{}
	for _, score := range cases {
		var got tried
		for built := range uint64(populations) {
			made := clusteredFrom(built,
				scored(built, functions, score, outsideShare))
			try(t, made, seedsFrom(built*drawsEach, each), kind, &got)
		}
		found[score] = got
	}
	return found
}

// TestTheIntervalHoldsWhatItSays is the acceptance test: on clustered
// populations at four scores, stopped where the stop rule stops, the
// interval holds the census score in at least 93% of 2,000 draws, and
// is no wider than the method makes it: the mean run is not costly.
func TestTheIntervalHoldsWhatItSays(t *testing.T) {
	found := across(t, ours, drawsEach)
	for _, score := range cases {
		got := found[score]
		t.Logf("score %.1f%%: held %.1f%% of %d, mean half-width %.2f, "+
			"mean run %.1f of %.0f", score*100, got.coverage()*100,
			got.draws, got.meanWidth(), got.meanRun(),
			float64(got.total)/float64(got.draws))
		if got.draws < populations*drawsEach || got.coverage() < least {
			t.Errorf("score %.1f%%: held %.3f of %d draws, want %.2f",
				score*100, got.coverage(), got.draws, least)
		}
		if costly(got, measuredRun[score]) {
			t.Errorf("score %.1f%%: a mean run of %.1f, measured %.1f: "+
				"the interval is wider than the method makes it",
				score*100, got.meanRun(), measuredRun[score])
		}
	}
}

// naiveDraws is how many draws of each population the anti-test takes:
// the gap it shows is wide, so fewer serve, defined so.
const naiveDraws = 25

// TestTheNaiveIntervalHoldsLess is the anti-test of the acceptance
// test: the same populations, with mutants taken as independent draws,
// hold the census score less often at every score, and less often than
// 93% at some. the test can fail.
func TestTheNaiveIntervalHoldsLess(t *testing.T) {
	theirs := across(t, naive, naiveDraws)
	mine := across(t, ours, naiveDraws)
	under := false
	for _, score := range cases {
		t.Logf("score %.1f%%: naive held %.1f%%, ours %.1f%%",
			score*100, theirs[score].coverage()*100,
			mine[score].coverage()*100)
		if theirs[score].coverage() >= mine[score].coverage() {
			t.Errorf("score %.1f%%: naive held %.3f, ours %.3f",
				score*100, theirs[score].coverage(),
				mine[score].coverage())
		}
		under = under || theirs[score].coverage() < least
	}
	if !under {
		t.Error("the naive interval held at every score")
	}
}

// census is the shape of the package the brief measured: 3,333
// mutants, 2,828 killed, 16 survived and the rest outside the score.
var census = shape{mutants: 3333, outside: 3333 - 2828 - 16, survivors: 16}

// TestACensusLikeOursHoldsAndSaves runs the stop rule on populations
// shaped like that package: the interval holds 99.4% in at least 93% of
// draws, and the mean count run before the stop is the saving.
func TestACensusLikeOursHoldsAndSaves(t *testing.T) {
	for _, kind := range []struct {
		name  string
		made  interval
		holds bool
	}{
		{"ours", ours, true},
		// the anti-test: mutants as independent draws stop sooner and
		// hold less often than 93%
		{"naive", naive, false},
	} {
		var got tried
		for built := range uint64(populations) {
			made := clusteredFrom(built, census)
			if made.killed != 2828 || made.counted != 2844 ||
				len(made.mutants) != 3333 {
				t.Fatalf("a census population of %d mutants, %d of %d "+
					"killed", len(made.mutants), made.killed, made.counted)
			}
			try(t, made, seedsFrom(built*drawsEach, drawsEach), kind.made,
				&got)
		}
		t.Logf("%s: held %.1f%% of %d, mean half-width %.2f, mean run "+
			"%.1f of 3,333", kind.name, got.coverage()*100, got.draws,
			got.meanWidth(), got.meanRun())
		if (got.coverage() >= least) != kind.holds {
			t.Errorf("%s: held %.3f, want at least %.2f: %v",
				kind.name, got.coverage(), least, kind.holds)
		}
		if kind.holds && costly(got, censusRun) {
			t.Errorf("%s: a mean run of %.1f, measured %.1f", kind.name,
				got.meanRun(), censusRun)
		}
	}
}

// wider is the package's interval a point wider each side.
func wider(made sample.Estimate) (float64, float64, bool) {
	low, high, known := ours(made)
	return max(low-1, 0), min(high+1, 100), known
}

// TestAWiderIntervalIsCostly is the anti-test of the bound on the mean
// run: the package's interval made a point wider each side still holds,
// but runs longer than the slack allows on census-shaped populations.
func TestAWiderIntervalIsCostly(t *testing.T) {
	var got tried
	for built := range uint64(populations) {
		try(t, clusteredFrom(built, census),
			seedsFrom(built*drawsEach, naiveDraws), wider, &got)
	}
	t.Logf("a point wider: mean run %.1f of 3,333", got.meanRun())
	if !costly(got, censusRun) {
		t.Errorf("a point wider ran %.1f, within %.0f%% of %.1f",
			got.meanRun(), slack*100, censusRun)
	}
}
