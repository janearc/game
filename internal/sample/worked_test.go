package sample

import (
	"slices"
	"testing"
)

// worked is a population small enough to work by hand: f0 of four
// mutants, three binary and one call; f1 of four guards; f2 of two
// binary and two return; and f3 of eight binary, never run. twenty in
// all. sorted, the functions are f0 to f3 and the operators as listed.
var worked = []Mutant{
	{"a1", "f0", "binary"}, {"a2", "f0", "binary"},
	{"a3", "f0", "binary"}, {"c1", "f0", "call"},
	{"g1", "f1", "guard"}, {"g2", "f1", "guard"},
	{"g3", "f1", "guard"}, {"g4", "f1", "guard"},
	{"h1", "f2", "binary"}, {"h2", "f2", "binary"},
	{"h3", "f2", "return"}, {"h4", "f2", "return"},
	{"p1", "f3", "binary"}, {"p2", "f3", "binary"},
	{"p3", "f3", "binary"}, {"p4", "f3", "binary"},
	{"p5", "f3", "binary"}, {"p6", "f3", "binary"},
	{"p7", "f3", "binary"}, {"p8", "f3", "binary"},
}

// recorded is a draw of these mutants with these fates recorded, in
// the order given, all of which must be accepted.
func recorded(t *testing.T, mutants []Mutant, fates []Fate,
	ids ...string) *Draw {
	t.Helper()
	population, err := New(mutants)
	if err != nil {
		t.Fatal(err)
	}
	draw := population.Draw(0)
	for at, id := range ids {
		if err := draw.Record(id, fates[at]); err != nil {
			t.Fatal(err)
		}
	}
	return draw
}

// within is the tolerance a hand-worked number is held to: the
// numbers below are worked to four decimal places of a point.
const within = 1e-4

// TestAWorkedSampleGivesTheHandNumbers: a1 and a2 killed, g1 killed, h1
// and h3 survived. the tallies, the sums, the effective count and the
// interval are each the number worked by hand here.
//
// f0: binary ran 2 of 3, call none, so 3 reached. each binary stands
// for 3/2, so weighted killed and counted are 3, scaled by 4/3 for the
// call not reached: 4 and 4. f1: one guard of four, killed: 4 and 4.
// f2: one binary, one return, both survived: 0 and 4. f3 ran nothing.
//
// sums over the three functions run: killed 8, counted 12; killed
// squared 16+16+0 = 32, counted squared 3 x 16 = 48, product 32. the
// score is 8/12 = 2/3, 66.6667 points.
//
// Kish's count is 12²/48 = 3. the spread is the sum of (k - 2/3 c)²:
// (4/3)² + (4/3)² + (8/3)² = 96/9 = 32/3. the variance is 3/2 x
// (32/3) / 12² = 1/9, and (2/3)(1/3) / (1/9) = 2, under 3, so the
// spread decides. 15 of 20 are unrun: the count is 2 / (3/4) = 8/3.
//
// Wilson at 2/3 over 8/3 draws: z²/n = 3.841459 x 3/8 = 1.440547. the
// centre is (0.666667 + 0.720274) / 2.440547 = 0.568291. the reach is
// 1.959964 / 2.440547 x sqrt(1/12 + 1.440547/(32/3)) = 0.803084 x
// sqrt(0.218385) = 0.375294. low 19.2996, high 94.3585.
func TestAWorkedSampleGivesTheHandNumbers(t *testing.T) {
	draw := recorded(t, worked, []Fate{Killed, Killed, Killed, Survived,
		Survived}, "a1", "a2", "g1", "h1", "h3")
	f0, f2 := draw.tallies[0], draw.tallies[2]
	if !slices.Equal(f0.ran, []int{2, 0}) || f0.reached != 3 ||
		f0.runs() != 2 || f0.weighted != (totals{4, 4}) {
		t.Errorf("f0's tally: %+v, %d run", f0, f0.runs())
	}
	if !slices.Equal(f2.ran, []int{1, 1}) || f2.reached != 4 ||
		f2.weighted != (totals{0, 4}) {
		t.Errorf("f2's tally: %+v", f2)
	}
	want := sums{killed: 8, counted: 12, killedSq: 32, countedSq: 48,
		product: 32, functions: 3, run: 5, kills: 3, survivals: 2}
	if draw.sums != want {
		t.Errorf("the sums: %+v, want %+v", draw.sums, want)
	}
	made := draw.Estimate()
	if got := draw.sums.effective(2.0/3, made); !near(got, 8.0/3, 1e-12) {
		t.Errorf("the effective count is %v, want 8/3", got)
	}
	if !near(made.Score, 200.0/3, 1e-12) || !near(made.Low, 19.2996,
		within) || !near(made.High, 94.3585, within) {
		t.Errorf("%+v, want 66.6667 (19.2996 to 94.3585)", made)
	}
}

// TestWhereTheSurvivorsSitMovesTheCount is the anti-test of the worked
// sample: the same run, the same score, with the survivors one in f0
// and one in f2 rather than both in f2. the spread is wider than the
// functions' worth, so the count is Kish's, 3, and the interval closes.
//
// f0: one binary killed, one survived: 3/2 and 3, by 4/3, 2 and 4. f1
// is 4 and 4. f2: binary killed, return survived: 2 and 4. the score is
// 8/12 again. the spread is (2/3)² + (4/3)² + (2/3)² = 24/9 = 8/3, the
// variance 3/2 x (8/3) / 144 = 1/36, so the spread is worth 8.
//
// the count is then 3 / (3/4) = 4. Wilson at 2/3 over 4 draws: z²/n =
// 0.960365, centre (0.666667 + 0.480182) / 1.960365 = 0.585018, reach
// 0.999796 x sqrt(1/18 + 0.060023) = 0.339899. low 24.5120, high
// 92.4917: narrower than the worked sample's, which the spread held.
func TestWhereTheSurvivorsSitMovesTheCount(t *testing.T) {
	draw := recorded(t, worked, []Fate{Killed, Survived, Killed, Killed,
		Survived}, "a1", "a2", "g1", "h1", "h3")
	made := draw.Estimate()
	if got := draw.sums.effective(2.0/3, made); !near(got, 4, 1e-12) {
		t.Errorf("the effective count is %v, want 4", got)
	}
	if !near(made.Score, 200.0/3, 1e-12) || !near(made.Low, 24.5120,
		within) || !near(made.High, 92.4917, within) {
		t.Errorf("%+v, want 66.6667 (24.5120 to 92.4917)", made)
	}
}

// lone is one function of three operators, one mutant each, and one
// other function of one, never run in the test below.
var lone = []Mutant{
	{"m0", "f", "a"}, {"m1", "f", "b"}, {"m2", "f", "c"},
	{"pad", "g", "a"}, {"pad2", "g", "a"},
}

// TestOneFunctionIsWorthOneDraw: m0 survived, m1 and m2 killed, every
// mutant of f and nothing else. one function is worth one draw: Kish's
// count is 3²/3² = 1, and a spread over one function has no variance.
// 2 of 5 are unrun, so the count is 1 / (2/5) = 5/2.
//
// the spread is (2 - 2/3 x 3)², nothing, but the swaps leave it at
// 2.2e-16, above nothing. only the count of functions keeps it out:
// with one function, 1/(1-1) would make the variance endless and the
// count nothing, and the interval not a number.
//
// Wilson at 2/3 over 5/2 draws: z²/n = 1.536584, centre (0.666667 +
// 0.768292) / 2.536584 = 0.565705, reach 0.772679 x sqrt(4/45 +
// 0.153658) = 0.380537. low 18.5168, high 94.6242.
func TestOneFunctionIsWorthOneDraw(t *testing.T) {
	draw := recorded(t, lone, []Fate{Survived, Killed, Killed}, "m0",
		"m1", "m2")
	running := draw.sums
	score := running.killed / running.counted
	spread := running.killedSq - 2*score*running.product +
		score*score*running.countedSq
	if !(spread > 0) || running.functions != 1 {
		t.Fatalf("the case is not the one worked: spread %v, %d "+
			"functions", spread, running.functions)
	}
	made := draw.Estimate()
	if got := running.effective(score, made); !near(got, 2.5, 1e-12) {
		t.Errorf("the effective count is %v, want 5/2", got)
	}
	if !near(made.Low, 18.5168, within) || !near(made.High, 94.6242,
		within) {
		t.Errorf("%+v, want 18.5168 to 94.6242", made)
	}
	// the anti-test: pad killed too makes two functions, and two are
	// worth more than one: Kish's (3 + 2)² / (3² + 2²) = 25/13, over
	// the 1/5 unrun, 125/13
	if err := draw.Record("pad", Killed); err != nil {
		t.Fatal(err)
	}
	two := draw.sums
	got := two.effective(two.killed/two.counted, draw.Estimate())
	if !near(got, 125.0/13, 1e-12) {
		t.Errorf("anti-test: two functions are worth %v, want 125/13",
			got)
	}
}
