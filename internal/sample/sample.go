// Package sample estimates a package's mutation score from some of its
// mutants: the order to run them in, the score and a 95% interval for
// the census score so far, and when to stop. it does no i/o and reads
// no clock. doc/game5-sample.md says how, and why that way.
package sample

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/count"
)

// Mutant is one mutant as the draw sees it: an id the caller knows it
// by, the function it is in and its operator, the kind of change.
type Mutant struct {
	ID       string
	Function string
	Operator string
}

// Fate is what became of a mutant that ran.
type Fate int

// the fates. Outside is a mutant that ran but sits outside the score,
// as the census counts it: one that would not build, or is marked
// equivalent.
const (
	Killed Fate = iota
	Survived
	Outside
)

// Population is every mutant of one package, sorted, so that the order
// they were given in decides nothing.
type Population struct {
	functions []function
	where     map[string]place
	total     int
}

// function is one function's mutants, by operator.
type function struct {
	name      string
	operators []operator
	size      int
}

// operator is the mutants of one operator in one function, by id.
type operator struct {
	name string
	ids  []string
}

// place is where a mutant sits: its function and operator, and its
// place in the sorted population, by index.
type place struct {
	function int
	operator int
	index    int
}

// Draw is one seeded order over a population, and the tally of what
// has been recorded against it so far.
type Draw struct {
	population *Population
	seed       uint64
	order      []string
	recorded   []bool
	tallies    []tally
	sums       sums
}

// tally is what has run in one function: per operator, how many ran,
// were killed and survived, and the function's weighted totals.
type tally struct {
	ran      []int
	killed   []int
	survived []int
	reached  int
	weighted totals
}

// totals is a function's weighted killed and weighted counted (killed
// plus survived): what it stands for of the whole population.
type totals struct {
	killed  float64
	counted float64
}

// sums is the running sums over functions that the estimate needs, and
// the plain counts of what ran.
type sums struct {
	killed, counted              float64
	killedSq, countedSq, product float64
	functions                    int
	run, kills, survivals        int
}

// Estimate is the score so far, in percent, with its 95% interval, and
// what it was made from. Score, Low and High mean nothing until
// something was killed or survived: then they are 50, 0 and 100.
type Estimate struct {
	Score, Low, High float64
	Killed, Survived int
	Run, Total       int
	Seed             uint64
}

// Budget is when a run may stop: when the interval's half-width is at
// most HalfWidth points (zero or less means five), or when Seconds of
// cpu are spent (zero or less means no limit on seconds).
type Budget struct {
	HalfWidth float64
	Seconds   float64
}

// Reason is why a run stops, or that it goes on.
type Reason int

// the reasons. Going is not a stop.
const (
	Going Reason = iota
	Interval
	Spent
	Every
)

// DefaultHalfWidth is the half-width a run stops at when the budget
// does not say: five points, as the brief defined it.
const DefaultHalfWidth = 5

// z is how many standard errors a 95% interval reaches each side: the
// 97.5th percentile of the standard normal, defined so.
const z = 1.959963984540054

// percent is how many points the whole is, defined as a hundred.
const percent = 100

// middle is the score a sample of nothing gives: half, defined so.
const middle = 0.5

// stream is the second word of the generator's state. it is fixed, so
// the seed alone decides the draw: defined so.
const stream = 0x67616d6535

// grouping is how many digits a comma groups, defined as three.
const grouping = 3

// New is the population of these mutants. an empty id, or two mutants
// with one id, is refused: an estimate finds a mutant by its id.
func New(mutants []Mutant) (*Population, error) {
	sorted := slices.Clone(mutants)
	slices.SortFunc(sorted, compare)
	population := &Population{where: map[string]place{}}
	for _, mutant := range sorted {
		if mutant.ID == "" {
			return nil, errors.New("sample: a mutant has no id")
		}
		if _, seen := population.where[mutant.ID]; seen {
			return nil, fmt.Errorf("sample: two mutants have id %q",
				mutant.ID)
		}
		population.add(mutant)
	}
	return population, nil
}

// compare orders mutants by function, then operator, then id.
func compare(one, other Mutant) int {
	return cmp.Or(
		strings.Compare(one.Function, other.Function),
		strings.Compare(one.Operator, other.Operator),
		strings.Compare(one.ID, other.ID),
	)
}

// add puts one mutant in, after every mutant that sorts before it.
func (population *Population) add(mutant Mutant) {
	last := count.Last(len(population.functions))
	if last < count.First ||
		population.functions[last].name != mutant.Function {
		population.functions = append(population.functions,
			function{name: mutant.Function})
		last = count.Next(last)
	}
	in := &population.functions[last]
	at := count.Last(len(in.operators))
	if at < count.First || in.operators[at].name != mutant.Operator {
		in.operators = append(in.operators,
			operator{name: mutant.Operator})
		at = count.Next(at)
	}
	in.operators[at].ids = append(in.operators[at].ids, mutant.ID)
	in.size++
	population.where[mutant.ID] = place{function: last, operator: at,
		index: population.total}
	population.total++
}

// Total is how many mutants the population has.
func (population *Population) Total() int { return population.total }

// Draw is the population's order to run in, from this seed, with
// nothing yet recorded.
func (population *Population) Draw(seed uint64) *Draw {
	random := rand.New(rand.NewPCG(seed, stream))
	turns := random.Perm(len(population.functions))
	dealt := make([][]string, len(population.functions))
	most := count.Nothing
	for at, in := range population.functions {
		dealt[at] = in.deal(random)
		most = max(most, in.size)
	}
	draw := &Draw{
		population: population,
		seed:       seed,
		order:      make([]string, count.Nothing, population.total),
		recorded:   make([]bool, population.total),
		tallies:    make([]tally, len(population.functions)),
	}
	for round := range most {
		for _, at := range turns {
			if hand := dealt[at]; round < len(hand) {
				draw.order = append(draw.order, hand[round])
			}
		}
	}
	for at, in := range population.functions {
		operators := len(in.operators)
		draw.tallies[at] = tally{
			ran:      make([]int, operators),
			killed:   make([]int, operators),
			survived: make([]int, operators),
		}
	}
	return draw
}

// deal is one function's mutants in the order they are to run:
// shuffled, then dealt out by operator, the first of each operator in
// the order the operators first appear, then the second of each.
func (in function) deal(random *rand.Rand) []string {
	var shuffled []string
	for _, kind := range in.operators {
		shuffled = append(shuffled, kind.ids...)
	}
	random.Shuffle(len(shuffled), func(one, other int) {
		shuffled[one], shuffled[other] = shuffled[other], shuffled[one]
	})
	of := map[string]int{}
	for at, kind := range in.operators {
		for _, id := range kind.ids {
			of[id] = at
		}
	}
	var hands [][]string
	hand := map[int]int{}
	for _, id := range shuffled {
		at, seen := hand[of[id]]
		if !seen {
			at = len(hands)
			hand[of[id]] = at
			hands = append(hands, nil)
		}
		hands[at] = append(hands[at], id)
	}
	dealt := make([]string, count.Nothing, len(shuffled))
	for round := range len(shuffled) {
		for _, held := range hands {
			if round < len(held) {
				dealt = append(dealt, held[round])
			}
		}
	}
	return dealt
}

// Seed is the seed the order was drawn from.
func (draw *Draw) Seed() uint64 { return draw.seed }

// Order is every mutant's id, in the order to run them.
func (draw *Draw) Order() []string { return slices.Clone(draw.order) }

// Record says what became of one mutant. an id the population does
// not have, one already recorded, or a fate that is none of the three
// is refused, and nothing is recorded.
func (draw *Draw) Record(id string, fate Fate) error {
	at, known := draw.population.where[id]
	switch {
	case !known:
		return fmt.Errorf("sample: no mutant has id %q", id)
	case draw.recorded[at.index]:
		return fmt.Errorf("sample: mutant %q is already recorded", id)
	case fate < Killed || fate > Outside:
		return fmt.Errorf("sample: mutant %q has no fate %d", id, fate)
	}
	draw.recorded[at.index] = true
	in := &draw.tallies[at.function]
	was := in.weighted
	if count.None(in.ran[at.operator]) {
		size := len(draw.population.functions[at.function].
			operators[at.operator].ids)
		in.reached += size
	}
	// the first mutant of a function makes it one of the sample
	if count.None(in.runs()) {
		draw.sums.functions++
	}
	in.ran[at.operator]++
	draw.sums.run++
	switch fate {
	case Killed:
		in.killed[at.operator]++
		draw.sums.kills++
	case Survived:
		in.survived[at.operator]++
		draw.sums.survivals++
	}
	in.weighted = in.weigh(draw.population.functions[at.function])
	draw.sums.swap(was, in.weighted)
	return nil
}

// runs is how many of the function's mutants have run.
func (in *tally) runs() int {
	ran := count.Nothing
	for _, many := range in.ran {
		ran += many
	}
	return ran
}

// weigh is the function's weighted totals: each operator run stands
// for its operator's mutants, and the operators run stand for the
// whole function, in the proportions they have.
func (in *tally) weigh(of function) totals {
	var killed, counted float64
	for at, kind := range of.operators {
		if count.None(in.ran[at]) {
			continue
		}
		each := float64(len(kind.ids)) / float64(in.ran[at])
		killed += each * float64(in.killed[at])
		counted += each * float64(in.killed[at]+in.survived[at])
	}
	share := float64(of.size) / float64(in.reached)
	return totals{killed: share * killed, counted: share * counted}
}

// swap takes a function's old totals out of the sums and puts its new
// ones in.
func (running *sums) swap(was, now totals) {
	running.killed += now.killed - was.killed
	running.counted += now.counted - was.counted
	running.killedSq += now.killed*now.killed - was.killed*was.killed
	running.countedSq += now.counted*now.counted -
		was.counted*was.counted
	running.product += now.killed*now.counted - was.killed*was.counted
}

// Estimate is the score so far and its 95% interval.
func (draw *Draw) Estimate() Estimate {
	running := draw.sums
	made := Estimate{
		Killed:   running.kills,
		Survived: running.survivals,
		Run:      running.run,
		Total:    draw.population.total,
		Seed:     draw.seed,
		Score:    middle * percent,
		High:     percent,
	}
	counted := running.kills + running.survivals
	if count.None(counted) {
		return made
	}
	if running.run == made.Total {
		exact := float64(running.kills) / float64(counted) * percent
		made.Score, made.Low, made.High = exact, exact, exact
		return made
	}
	score := running.killed / running.counted
	low, high := wilson(score, running.effective(score, made))
	made.Score = score * percent
	made.Low = min(low, score) * percent
	made.High = max(high, score) * percent
	return made
}

// effective is how many independent draws the sample is worth: the
// smaller of what its spread over functions shows and what its
// functions could be worth at most, over the share not yet run.
func (running sums) effective(score float64, made Estimate) float64 {
	unrun := float64(made.Total-made.Run) / float64(made.Total)
	most := running.counted * running.counted / running.countedSq
	spread := running.killedSq - 2*score*running.product +
		score*score*running.countedSq
	clusters := float64(running.functions)
	mixed := made.Killed > count.Nothing && made.Survived > count.Nothing
	if mixed && running.functions > count.One && spread > count.Nothing {
		variance := clusters / (clusters - count.One) * spread /
			(running.counted * running.counted)
		most = min(most, score*(count.One-score)/variance)
	}
	return most / unrun
}

// wilson is the Wilson score interval at this score for n independent
// draws, as fractions.
func wilson(score, n float64) (float64, float64) {
	squared := z * z / n
	centre := (score + squared/2) / (count.One + squared)
	reach := z / (count.One + squared) *
		math.Sqrt(score*(count.One-score)/n+squared/(4*n))
	return max(centre-reach, count.Nothing), min(centre+reach, count.One)
}

// HalfWidth is half the interval's width, in points.
func (made Estimate) HalfWidth() float64 { return (made.High - made.Low) / 2 }

// Line is the estimate as a person reads it, with why the run stopped
// or that it goes on.
func (made Estimate) Line(why Reason) string {
	score := "no score yet"
	if count.Positive(made.Killed + made.Survived) {
		score = fmt.Sprintf("%.1f%% (%.1f to %.1f)",
			made.Score, made.Low, made.High)
	}
	return fmt.Sprintf("%s, %s of %s run, %s, seed %d", score,
		grouped(made.Run), grouped(made.Total), why.said(), made.Seed)
}

// grouped is a count with commas between each three digits.
func grouped(many int) string {
	digits := strconv.Itoa(many)
	var out strings.Builder
	for at, digit := range digits {
		left := len(digits) - at
		if at > count.First && left%grouping == count.Nothing {
			out.WriteByte(',')
		}
		out.WriteRune(digit)
	}
	return out.String()
}

// String is the reason as one word or two.
func (why Reason) String() string {
	switch why {
	case Interval:
		return "interval"
	case Spent:
		return "budget"
	case Every:
		return "every mutant"
	}
	return "going"
}

// said is the reason as Line puts it.
func (why Reason) said() string {
	if why == Going {
		return "running"
	}
	return "stopped: " + why.String()
}

// Stop is whether a run with this estimate, having spent that many
// cpu seconds, stops, and why. every mutant run comes first, then the
// interval, then the budget.
func Stop(made Estimate, budget Budget, spent float64) Reason {
	wanted := budget.HalfWidth
	if !(wanted > count.Nothing) {
		wanted = DefaultHalfWidth
	}
	switch {
	case made.Run >= made.Total:
		return Every
	case count.Positive(made.Killed+made.Survived) &&
		made.HalfWidth() <= wanted:
		return Interval
	case budget.Seconds > count.Nothing && spent >= budget.Seconds:
		return Spent
	}
	return Going
}
