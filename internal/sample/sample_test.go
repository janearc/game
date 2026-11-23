package sample_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// small is a population of three functions: f0 of five mutants over
// two operators, f1 of three over three operators, and f2 of one.
var small = []sample.Mutant{
	{"a", "f0", "binary"}, {"b", "f0", "binary"}, {"c", "f0", "binary"},
	{"d", "f0", "call"}, {"e", "f0", "call"},
	{"f", "f1", "binary"}, {"g", "f1", "call"}, {"h", "f1", "guard"},
	{"i", "f2", "guard"},
}

// populationOf is the population of these mutants, which must be
// accepted.
func populationOf(t *testing.T, mutants []sample.Mutant) *sample.Population {
	t.Helper()
	population, err := sample.New(mutants)
	if err != nil {
		t.Fatal(err)
	}
	return population
}

// record records each id with its fate, which must be accepted.
func record(t *testing.T, draw *sample.Draw, ids []string,
	fate func(string) sample.Fate) {
	t.Helper()
	for _, id := range ids {
		if err := draw.Record(id, fate(id)); err != nil {
			t.Fatal(err)
		}
	}
}

// all is the fate of every mutant: this one.
func all(fate sample.Fate) func(string) sample.Fate {
	return func(string) sample.Fate { return fate }
}

// TestTheOrderIsTheSameWhateverOrderTheMutantsCameIn: permuted input,
// the same seed, the same order. the anti-test: another seed gives
// another order.
func TestTheOrderIsTheSameWhateverOrderTheMutantsCameIn(t *testing.T) {
	made := clusteredFrom(count.One, shape{functions: 40})
	want := populationOf(t, made.mutants).Draw(7).Order()
	if len(want) != len(made.mutants) {
		t.Fatalf("an order of %d, from %d mutants", len(want),
			len(made.mutants))
	}
	random := rand.New(rand.NewPCG(3, 4))
	for range 5 {
		shuffled := slices.Clone(made.mutants)
		random.Shuffle(len(shuffled), func(one, other int) {
			shuffled[one], shuffled[other] = shuffled[other], shuffled[one]
		})
		got := populationOf(t, shuffled).Draw(7).Order()
		if !slices.Equal(got, want) {
			t.Fatal("a permuted input gave another order")
		}
	}
	other := populationOf(t, made.mutants).Draw(8).Order()
	if slices.Equal(other, want) {
		t.Error("anti-test: seeds 7 and 8 gave the same order")
	}
}

// functionOf is each mutant's function, by id.
func functionOf(mutants []sample.Mutant) map[string]string {
	of := map[string]string{}
	for _, mutant := range mutants {
		of[mutant.ID] = mutant.Function
	}
	return of
}

// stratified is whether an order keeps the rule: no function gets its
// next mutant until every function with that many has had its turn.
func stratified(order []string, mutants []sample.Mutant) bool {
	of := functionOf(mutants)
	sizes := map[string]int{}
	for _, mutant := range mutants {
		sizes[mutant.Function]++
	}
	had := map[string]int{}
	for _, id := range order {
		turn := had[of[id]]
		for function, size := range sizes {
			if size > turn && had[function] < turn {
				return false
			}
		}
		had[of[id]]++
	}
	return true
}

// TestNoFunctionGetsASecondBeforeEveryFunctionHasOne: in the order, a
// function's next mutant waits for every function with that many to
// have had its turn. the anti-test: a plain shuffle breaks the rule.
func TestNoFunctionGetsASecondBeforeEveryFunctionHasOne(t *testing.T) {
	made := clusteredFrom(2, shape{functions: 30})
	population := populationOf(t, made.mutants)
	for seed := range uint64(10) {
		if !stratified(population.Draw(seed).Order(), made.mutants) {
			t.Fatalf("seed %d: a function had a second mutant early", seed)
		}
	}
	plain := population.Draw(count.Nothing).Order()
	rand.New(rand.NewPCG(5, 6)).Shuffle(len(plain), func(one, other int) {
		plain[one], plain[other] = plain[other], plain[one]
	})
	if stratified(plain, made.mutants) {
		t.Error("anti-test: a plain shuffle kept the rule")
	}
}

// spread is whether an order keeps the rule within each function: no
// operator gets a second mutant until every operator has had one.
func spread(order []string, mutants []sample.Mutant) bool {
	kinds := map[string]map[string]int{}
	kindOf := map[string]sample.Mutant{}
	for _, mutant := range mutants {
		if kinds[mutant.Function] == nil {
			kinds[mutant.Function] = map[string]int{}
		}
		kinds[mutant.Function][mutant.Operator]++
		kindOf[mutant.ID] = mutant
	}
	had := map[string]map[string]int{}
	for _, id := range order {
		mutant := kindOf[id]
		if had[mutant.Function] == nil {
			had[mutant.Function] = map[string]int{}
		}
		turn := had[mutant.Function][mutant.Operator]
		for kind, size := range kinds[mutant.Function] {
			if size > turn && had[mutant.Function][kind] < turn {
				return false
			}
		}
		had[mutant.Function][mutant.Operator]++
	}
	return true
}

// TestNoOperatorGetsASecondBeforeEveryOperatorHasOne: within each
// function, the operators take turns. the anti-test: the mutants in
// sorted order, operator by operator, break the rule.
func TestNoOperatorGetsASecondBeforeEveryOperatorHasOne(t *testing.T) {
	made := clusteredFrom(3, shape{functions: 30})
	population := populationOf(t, made.mutants)
	for seed := range uint64(10) {
		if !spread(population.Draw(seed).Order(), made.mutants) {
			t.Fatalf("seed %d: an operator had a second mutant early",
				seed)
		}
	}
	sorted := slices.Clone(made.mutants)
	slices.SortStableFunc(sorted, byOperator)
	var ids []string
	for _, mutant := range sorted {
		ids = append(ids, mutant.ID)
	}
	if spread(ids, made.mutants) {
		t.Error("anti-test: operator by operator kept the rule")
	}
}

// lopsided is one function of nine binary mutants and one call.
var lopsided = []sample.Mutant{
	{"b1", "f", "binary"}, {"b2", "f", "binary"}, {"b3", "f", "binary"},
	{"b4", "f", "binary"}, {"b5", "f", "binary"}, {"b6", "f", "binary"},
	{"b7", "f", "binary"}, {"b8", "f", "binary"}, {"b9", "f", "binary"},
	{"c1", "f", "call"},
}

// TestAFunctionsFirstIsAnyOfItsMutants: the first mutant of a function
// is any of them with equal chance, so its weight is the function's
// size. the lone call comes first about one draw in ten. the
// anti-test: that is far from one in two, which choosing an operator
// first would give.
func TestAFunctionsFirstIsAnyOfItsMutants(t *testing.T) {
	population := populationOf(t, lopsided)
	const draws = 2000
	first := count.Nothing
	for seed := range uint64(draws) {
		if population.Draw(seed).Order()[count.First] == "c1" {
			first++
		}
	}
	share := float64(first) / draws
	// a tenth, give or take four standard errors of 2,000 draws
	if math.Abs(share-0.1) > 4*math.Sqrt(0.1*0.9/draws) {
		t.Errorf("the call came first in %.3f of draws, want 0.1", share)
	}
	if math.Abs(share-0.5) <= 4*math.Sqrt(0.5*0.5/draws) {
		t.Errorf("anti-test: %.3f is within reach of a half", share)
	}
}

// TestOperatorsAreWeighedByTheirSize: one binary killed and the call
// survived is nine parts killed in ten, not half. the anti-test: the
// other way about is one in ten.
func TestOperatorsAreWeighedByTheirSize(t *testing.T) {
	for _, each := range []struct {
		binary, call sample.Fate
		want         float64
	}{
		{sample.Killed, sample.Survived, 90},
		{sample.Survived, sample.Killed, 10},
	} {
		draw := populationOf(t, lopsided).Draw(count.Nothing)
		record(t, draw, []string{"b1"}, all(each.binary))
		record(t, draw, []string{"c1"}, all(each.call))
		if got := draw.Estimate().Score; math.Abs(got-each.want) > 1e-9 {
			t.Errorf("binary %d, call %d: %v, want %v", each.binary,
				each.call, got, each.want)
		}
	}
}

// TestFunctionsAreWeighedByTheirSize: f0 of five killed and f2 of one
// survived is five in six. the anti-test: the other way about is one
// in six.
func TestFunctionsAreWeighedByTheirSize(t *testing.T) {
	for _, each := range []struct {
		big, lone sample.Fate
		want      float64
	}{
		{sample.Killed, sample.Survived, 500.0 / 6},
		{sample.Survived, sample.Killed, 100.0 / 6},
	} {
		draw := populationOf(t, small).Draw(count.Nothing)
		record(t, draw, []string{"a"}, all(each.big))
		record(t, draw, []string{"i"}, all(each.lone))
		if got := draw.Estimate().Score; math.Abs(got-each.want) > 1e-9 {
			t.Errorf("big %d, lone %d: %v, want %v", each.big, each.lone,
				got, each.want)
		}
	}
}

// fates is small's fates: two survived, one outside, the rest killed.
func fates(id string) sample.Fate {
	switch id {
	case "d", "h":
		return sample.Survived
	case "e":
		return sample.Outside
	}
	return sample.Killed
}

// TestTheWholePopulationGivesTheCensusExactly: every mutant recorded,
// the score is killed over counted, with no width. the anti-test: one
// short, the interval has width.
func TestTheWholePopulationGivesTheCensusExactly(t *testing.T) {
	draw := populationOf(t, small).Draw(11)
	order := draw.Order()
	record(t, draw, order[:count.Last(len(order))], fates)
	short := draw.Estimate()
	if !(short.High > short.Low) {
		t.Errorf("anti-test: one short has no width: %+v", short)
	}
	record(t, draw, order[count.Last(len(order)):], fates)
	whole := draw.Estimate()
	want := 6.0 / 8 * 100
	if whole.Score != want || whole.Low != want || whole.High != want {
		t.Errorf("the census is %+v, want %v exactly", whole, want)
	}
	if whole.Killed != 6 || whole.Survived != 2 || whole.Run != 9 ||
		whole.Total != 9 || whole.Seed != 11 {
		t.Errorf("the census counts %+v", whole)
	}
}

// TestNoSurvivorsDoesNotGiveZeroWidth: everything run so far killed,
// the interval still reaches below 100. the anti-test: everything run
// and killed has no width.
func TestNoSurvivorsDoesNotGiveZeroWidth(t *testing.T) {
	made := clusteredFrom(4, shape{functions: 60})
	draw := populationOf(t, made.mutants).Draw(count.Nothing)
	order := draw.Order()
	record(t, draw, order[:30], all(sample.Killed))
	some := draw.Estimate()
	if some.Score != 100 || some.High != 100 || !(some.Low < 100) {
		t.Errorf("thirty killed: %+v", some)
	}
	record(t, draw, order[30:], all(sample.Killed))
	if every := draw.Estimate(); every.Low != 100 || every.High != 100 {
		t.Errorf("anti-test: every mutant killed: %+v", every)
	}
}

// TestNothingSampledGivesZeroToAHundred: before anything is killed or
// survives, the interval is 0 to 100, even after mutants outside the
// score. the anti-test: one killed narrows it.
func TestNothingSampledGivesZeroToAHundred(t *testing.T) {
	draw := populationOf(t, small).Draw(count.Nothing)
	for _, outside := range []string{"", "e"} {
		if outside != "" {
			record(t, draw, []string{outside}, fates)
		}
		made := draw.Estimate()
		if made.Low != 0 || made.High != 100 || made.Score != 50 {
			t.Errorf("after %q: %+v", outside, made)
		}
	}
	record(t, draw, []string{"a"}, fates)
	if made := draw.Estimate(); made.Low == 0 && made.High == 100 {
		t.Errorf("anti-test: one killed: %+v", made)
	}
}

// TestNothingAtAllIsTheWholePopulation: a package with no mutants has
// every mutant run, and no score.
func TestNothingAtAllIsTheWholePopulation(t *testing.T) {
	made := populationOf(t, nil).Draw(count.Nothing).Estimate()
	if sample.Stop(made, sample.Budget{}, 0) != sample.Every ||
		made.Low != 0 || made.High != 100 {
		t.Errorf("no mutants: %+v", made)
	}
}

// TestNewRefusesWhatItCannotFind: an empty id, or two mutants with one
// id. the anti-test: distinct ids are taken.
func TestNewRefusesWhatItCannotFind(t *testing.T) {
	for _, mutants := range [][]sample.Mutant{
		{{"", "f", "binary"}},
		{{"a", "f", "binary"}, {"a", "g", "call"}},
	} {
		if _, err := sample.New(mutants); err == nil {
			t.Errorf("%v was taken", mutants)
		}
	}
	if _, err := sample.New(small); err != nil {
		t.Errorf("anti-test: %v", err)
	}
}

// TestRecordRefusesAndRecordsNothing: an unknown id, a mutant twice, a
// fate that is not one. each refusal leaves the estimate as it was.
// the anti-test: a known id, once, with a fate, is recorded.
func TestRecordRefusesAndRecordsNothing(t *testing.T) {
	draw := populationOf(t, small).Draw(count.Nothing)
	record(t, draw, []string{"a"}, all(sample.Killed))
	before := draw.Estimate()
	for _, bad := range []struct {
		id   string
		fate sample.Fate
	}{
		{"zz", sample.Killed},
		{"a", sample.Survived},
		{"b", sample.Fate(-1)},
		{"b", sample.Outside + 1},
	} {
		if err := draw.Record(bad.id, bad.fate); err == nil {
			t.Errorf("%q, %d was recorded", bad.id, bad.fate)
		}
		if draw.Estimate() != before {
			t.Errorf("%q, %d moved the estimate", bad.id, bad.fate)
		}
	}
	if err := draw.Record("b", sample.Survived); err != nil {
		t.Errorf("anti-test: %v", err)
	}
	if draw.Estimate().Run != 2 {
		t.Error("anti-test: b was not recorded")
	}
}

// TestTheDrawSaysItsSeed: a draw keeps its seed.
func TestTheDrawSaysItsSeed(t *testing.T) {
	draw := populationOf(t, small).Draw(42)
	if draw.Seed() != 42 || draw.Estimate().Seed != 42 {
		t.Errorf("seed %d", draw.Seed())
	}
	order := draw.Order()
	order[count.First] = "changed"
	if draw.Order()[count.First] == "changed" {
		t.Error("the order handed out is the draw's own")
	}
}

// narrow is an estimate five points wide each side, part run.
var narrow = sample.Estimate{Score: 95, Low: 90, High: 100, Killed: 9,
	Survived: 1, Run: 10, Total: 100}

// TestStopSaysWhy: each reason, and an anti-test for each that changes
// the one thing it is about.
func TestStopSaysWhy(t *testing.T) {
	wide := narrow
	wide.Low = 89.9
	whole := wide
	whole.Run = whole.Total
	none := narrow
	none.Killed, none.Survived = count.Nothing, count.Nothing
	// more survived than were killed: still something counted
	lost := narrow
	lost.Killed, lost.Survived = count.One, 9
	for _, each := range []struct {
		name   string
		made   sample.Estimate
		budget sample.Budget
		spent  float64
		want   sample.Reason
	}{
		{"interval", narrow, sample.Budget{}, 0, sample.Interval},
		{"anti: a hair wider", wide, sample.Budget{}, 0, sample.Going},
		{"anti: nothing counted", none, sample.Budget{}, 0, sample.Going},
		{"more survived than killed", lost, sample.Budget{}, 0,
			sample.Interval},
		{"asked wider", wide, sample.Budget{HalfWidth: 6}, 0,
			sample.Interval},
		{"anti: asked narrower", narrow, sample.Budget{HalfWidth: 4}, 0,
			sample.Going},
		{"not a number asks five", narrow,
			sample.Budget{HalfWidth: math.NaN()}, 0, sample.Interval},
		{"spent", wide, sample.Budget{Seconds: 60}, 60, sample.Spent},
		{"anti: not yet spent", wide, sample.Budget{Seconds: 60}, 59.9,
			sample.Going},
		{"anti: no limit", wide, sample.Budget{}, 1e9, sample.Going},
		{"every mutant", whole, sample.Budget{Seconds: 60}, 60,
			sample.Every},
		{"anti: one short", wide, sample.Budget{}, 0, sample.Going},
	} {
		got := sample.Stop(each.made, each.budget, each.spent)
		if got != each.want {
			t.Errorf("%s: %v, want %v", each.name, got, each.want)
		}
	}
}

// TestTheLineReadsAsTheDocSays: the line in doc/game5-sample.md, and
// the line before anything is counted.
func TestTheLineReadsAsTheDocSays(t *testing.T) {
	made := sample.Estimate{Score: 99.1, Low: 97.8, High: 99.7,
		Killed: 200, Survived: 2, Run: 212, Total: 3333, Seed: 7}
	want := "99.1% (97.8 to 99.7), 212 of 3,333 run, stopped: " +
		"interval, seed 7"
	if got := made.Line(sample.Interval); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	blank := sample.Estimate{Score: 50, High: 100, Total: 1234567}
	want = "no score yet, 0 of 1,234,567 run, running, seed 0"
	if got := blank.Line(sample.Going); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	for why, word := range map[sample.Reason]string{
		sample.Going: "going", sample.Interval: "interval",
		sample.Spent: "budget", sample.Every: "every mutant",
	} {
		if why.String() != word {
			t.Errorf("%d is %q, want %q", why, why.String(), word)
		}
	}
	short := sample.Estimate{Total: 999}.Line(sample.Every)
	if !strings.Contains(short, "of 999 run, stopped: every mutant") {
		t.Errorf("%q", short)
	}
	// more survived than were killed is still a score: the count is of
	// both, not the one less the other
	lost := sample.Estimate{Score: 25, Low: 4.6, High: 69.9, Killed: 1,
		Survived: 3, Run: 4, Total: 50}
	want = "25.0% (4.6 to 69.9), 4 of 50 run, running, seed 0"
	if got := lost.Line(sample.Going); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// TestASeedGivesTheSameOrderInEveryBuild: small drawn from seed 7 is
// this order, so a run written down by its seed can be made again
// after the code is rebuilt. the anti-test: seed 8 is another order.
func TestASeedGivesTheSameOrderInEveryBuild(t *testing.T) {
	population := populationOf(t, small)
	want := []string{"b", "i", "h", "d", "f", "a", "g", "e", "c"}
	if got := population.Draw(7).Order(); !slices.Equal(got, want) {
		t.Errorf("seed 7: %q, want %q", got, want)
	}
	if got := population.Draw(8).Order(); slices.Equal(got, want) {
		t.Errorf("anti-test: seed 8 gave seed 7's order %q", got)
	}
}
