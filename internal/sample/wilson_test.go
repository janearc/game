package sample

import (
	"math"
	"testing"
)

// near is whether two numbers agree to within a tolerance.
func near(got, want, within float64) bool {
	return math.Abs(got-want) <= within
}

// TestZIsTheNinetySevenAndAHalfthPercentile: the standard normal puts
// 97.5% below z, to twelve places. the anti-test: the 1.96 everyone
// writes is off in the sixth.
func TestZIsTheNinetySevenAndAHalfthPercentile(t *testing.T) {
	below := func(at float64) float64 {
		return math.Erfc(-at/math.Sqrt2) / 2
	}
	if !near(below(z), 0.975, 1e-12) {
		t.Errorf("%v puts %v below it", z, below(z))
	}
	if near(below(1.96), 0.975, 1e-6) {
		t.Error("anti-test: 1.96 is as good as z")
	}
}

// TestWilsonMatchesTheTables: the 95% Wilson interval for 5, 10 and 0
// of 10, to four places as published. the anti-test: the same shares
// of 20 are narrower.
func TestWilsonMatchesTheTables(t *testing.T) {
	for _, each := range []struct {
		score, low, high float64
	}{
		{0.5, 0.2366, 0.7634},
		{1, 0.7225, 1},
		{0, 0, 0.2775},
	} {
		low, high := wilson(each.score, 10)
		if !near(low, each.low, 5e-5) || !near(high, each.high, 5e-5) {
			t.Errorf("%v of 10: %v to %v, want %v to %v", each.score,
				low, high, each.low, each.high)
		}
		low, high = wilson(each.score, 20)
		if near(low, each.low, 5e-5) && near(high, each.high, 5e-5) {
			t.Errorf("anti-test: %v of 20 is as wide as of 10",
				each.score)
		}
	}
	if low, high := wilson(0.9, math.Inf(1)); low != 0.9 || high != 0.9 {
		t.Errorf("endless draws: %v to %v", low, high)
	}
}

// TestTheFunctionsHoldTheIntervalOpen: one survivor in a function of
// one, among nine killed functions of ten, shows a spread worth more
// draws than the functions are. the effective count is the functions'
// worth. the anti-test: with the spread wider than the functions'
// worth, the spread decides.
func TestTheFunctionsHoldTheIntervalOpen(t *testing.T) {
	running := sums{functions: 10, kills: 9, survivals: 1}
	for range 9 {
		running.swap(totals{}, totals{killed: 10, counted: 10})
	}
	running.swap(totals{}, totals{killed: 0, counted: 1})
	made := Estimate{Killed: 9, Survived: 1, Run: 10, Total: 1000}
	score := running.killed / running.counted
	worth := running.counted * running.counted / running.countedSq /
		(990.0 / 1000)
	if got := running.effective(score, made); !near(got, worth, 1e-9) {
		t.Errorf("one lone survivor: %v, want the functions' %v", got,
			worth)
	}
	// the anti-test: the survivor in a function of ten, so the spread
	// is wide and the functions are worth more than it shows
	wide := sums{functions: 10, kills: 9, survivals: 1}
	for range 9 {
		wide.swap(totals{}, totals{killed: 10, counted: 10})
	}
	wide.swap(totals{}, totals{killed: 0, counted: 10})
	score = wide.killed / wide.counted
	worth = wide.counted * wide.counted / wide.countedSq /
		(990.0 / 1000)
	if got := wide.effective(score, made); !(got < worth) {
		t.Errorf("anti-test: a wide spread gave %v, the functions %v",
			got, worth)
	}
}
