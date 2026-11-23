package sample_test

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// drawnSample is a small population drawn at random, a fate for each
// mutant, a seed, and how far into the order the sample runs.
type drawnSample struct {
	mutants []sample.Mutant
	fates   map[string]sample.Fate
	seed    uint64
	taken   int
}

// drawSample draws a population of up to most mutants over a few
// functions and operators, with any fates.
func drawSample(t *rapid.T, most int) drawnSample {
	size := rapid.IntRange(count.One, most).Draw(t, "mutants")
	out := drawnSample{fates: map[string]sample.Fate{}}
	for at := range size {
		mutant := sample.Mutant{
			ID: fmt.Sprintf("m%d", at),
			Function: fmt.Sprintf("f%d",
				rapid.IntRange(0, 5).Draw(t, "function")),
			Operator: rapid.SampledFrom(operators).Draw(t, "operator"),
		}
		out.mutants = append(out.mutants, mutant)
		out.fates[mutant.ID] = sample.Fate(
			rapid.IntRange(int(sample.Killed), int(sample.Outside)).
				Draw(t, "fate"))
	}
	out.seed = rapid.Uint64().Draw(t, "seed")
	out.taken = rapid.IntRange(count.Nothing, size).Draw(t, "taken")
	return out
}

// estimateOf is the estimate after recording these ids of the drawn
// sample.
func (drawn drawnSample) estimateOf(t *rapid.T, ids []string) sample.Estimate {
	population, err := sample.New(drawn.mutants)
	if err != nil {
		t.Fatal(err)
	}
	draw := population.Draw(drawn.seed)
	for _, id := range ids {
		if err := draw.Record(id, drawn.fates[id]); err != nil {
			t.Fatal(err)
		}
	}
	return draw.Estimate()
}

// order is the drawn sample's order to run in.
func (drawn drawnSample) order(t *rapid.T) []string {
	population, err := sample.New(drawn.mutants)
	if err != nil {
		t.Fatal(err)
	}
	return population.Draw(drawn.seed).Order()
}

// mostMutants is how many mutants a drawn population has at most,
// defined small so a check is quick.
const mostMutants = 40

// TestTheIntervalHoldsTheEstimateInsideNoughtToAHundred: for any
// sample, low is at most the score, the score at most high, and both
// lie in 0 to 100.
func TestTheIntervalHoldsTheEstimateInsideNoughtToAHundred(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		drawn := drawSample(t, mostMutants)
		made := drawn.estimateOf(t, drawn.order(t)[:drawn.taken])
		if !(made.Low >= 0 && made.Low <= made.Score &&
			made.Score <= made.High && made.High <= 100) {
			t.Fatalf("%+v", made)
		}
	})
}

// TestTheWholePopulationIsNeverWider: the same sample grown to the
// whole population gives an interval no wider than it had, of no width,
// at killed over counted.
func TestTheWholePopulationIsNeverWider(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		drawn := drawSample(t, mostMutants)
		order := drawn.order(t)
		part := drawn.estimateOf(t, order[:drawn.taken])
		whole := drawn.estimateOf(t, order)
		if whole.HalfWidth() > part.HalfWidth() {
			t.Fatalf("grown from %+v to %+v", part, whole)
		}
		if !count.Positive(whole.Killed + whole.Survived) {
			return
		}
		want := float64(whole.Killed) /
			float64(whole.Killed+whole.Survived) * 100
		if whole.Score != want || whole.Low != want ||
			whole.High != want {
			t.Fatalf("the census is %+v, want %v exactly", whole, want)
		}
	})
}

// TestTheRecordingOrderDoesNotMatter: the same mutants recorded in
// another order give the same estimate, to rounding.
func TestTheRecordingOrderDoesNotMatter(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		drawn := drawSample(t, mostMutants)
		taken := drawn.order(t)[:drawn.taken]
		swapped := slices.Clone(taken)
		slices.Reverse(swapped)
		one, other := drawn.estimateOf(t, taken),
			drawn.estimateOf(t, swapped)
		for _, pair := range [][2]float64{
			{one.Score, other.Score}, {one.Low, other.Low},
			{one.High, other.High},
		} {
			if math.Abs(pair[0]-pair[1]) > 1e-9 {
				t.Fatalf("%+v against %+v", one, other)
			}
		}
	})
}
