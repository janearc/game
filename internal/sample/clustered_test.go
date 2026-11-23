package sample_test

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// shape is how a clustered population is made: how many functions, or
// how many mutants in all when mutants is not nothing; how many sit
// outside the score; and how many of the rest survive.
type shape struct {
	functions int
	mutants   int
	outside   int
	survivors int
}

// clustered is a population shaped like a real package's: functions of
// 1 to 60 mutants, most small; operators of a few kinds, some common;
// and the survivors packed into a few functions, each of those losing
// between 30% and all of its counted mutants, one operator first.
type clustered struct {
	mutants []sample.Mutant
	fates   map[string]sample.Fate
	killed  int
	counted int
}

// operators is the kinds of change a clustered population uses.
var operators = []string{"binary", "assign", "literal", "call", "guard",
	"return"}

// largest is the most mutants a clustered function has, defined as 60.
const largest = 60

// scored is the shape of a few hundred functions, a share of them
// outside the score, and the rest at this score, as a fraction. the
// mutants are counted from the seed's sizes first, so the shares are
// exact.
func scored(seed uint64, functions int, score, outside float64) shape {
	sizes := sizesFrom(rand.New(rand.NewPCG(seed, count.One)), functions,
		count.Nothing)
	total := count.Nothing
	for _, size := range sizes {
		total += size
	}
	out := int(math.Round(outside * float64(total)))
	counted := total - out
	return shape{
		functions: functions,
		outside:   out,
		survivors: int(math.Round((1 - score) * float64(counted))),
	}
}

// sizesFrom is the sizes of the functions: that many, or as many as
// make up mutants in all when mutants is not nothing, the last cut to
// fit. cubed, so most functions are small and a few are large.
func sizesFrom(random *rand.Rand, functions, mutants int) []int {
	var sizes []int
	total := count.Nothing
	for len(sizes) < functions || total < mutants {
		size := count.One + int(float64(largest-count.One)*
			math.Pow(random.Float64(), 3))
		if count.Positive(mutants) {
			size = min(size, mutants-total)
		}
		sizes = append(sizes, size)
		total += size
		if count.Positive(mutants) && total == mutants {
			break
		}
	}
	return sizes
}

// clusteredFrom makes a clustered population of this shape from the
// seed.
func clusteredFrom(seed uint64, made shape) clustered {
	random := rand.New(rand.NewPCG(seed, count.One))
	sizes := sizesFrom(random, made.functions, made.mutants)
	out := clustered{fates: map[string]sample.Fate{}}
	var byFunction [][]sample.Mutant
	for at, size := range sizes {
		var mutants []sample.Mutant
		for each := range size {
			// squared, so the first operators are the common ones
			kind := operators[int(float64(len(operators))*
				math.Pow(random.Float64(), 2))]
			mutants = append(mutants, sample.Mutant{
				ID:       fmt.Sprintf("f%d.m%d", at, each),
				Function: fmt.Sprintf("f%d", at),
				Operator: kind,
			})
		}
		out.mutants = append(out.mutants, mutants...)
		byFunction = append(byFunction, mutants)
	}
	outside := map[string]bool{}
	for _, at := range random.Perm(len(out.mutants))[:made.outside] {
		outside[out.mutants[at].ID] = true
	}
	for at, mutants := range byFunction {
		var counted []sample.Mutant
		for _, mutant := range mutants {
			if outside[mutant.ID] {
				out.fates[mutant.ID] = sample.Outside
				continue
			}
			out.fates[mutant.ID] = sample.Killed
			counted = append(counted, mutant)
		}
		// survivors cluster by operator too: sorted by operator, a
		// function's survivors are the first of its counted mutants
		slices.SortStableFunc(counted, byOperator)
		byFunction[at] = counted
		out.counted += len(counted)
	}
	left := made.survivors
	for _, at := range random.Perm(len(byFunction)) {
		counted := byFunction[at]
		share := 0.3 + 0.7*random.Float64()
		lose := min(left, int(math.Ceil(share*float64(len(counted)))))
		for _, mutant := range counted[:lose] {
			out.fates[mutant.ID] = sample.Survived
		}
		left -= lose
	}
	// a shape asking more survivors than the functions' shares give
	// gets the rest from the functions in order
	for _, counted := range byFunction {
		for _, mutant := range counted {
			if count.Positive(left) &&
				out.fates[mutant.ID] == sample.Killed {
				out.fates[mutant.ID] = sample.Survived
				left--
			}
		}
	}
	out.killed = out.counted - made.survivors
	return out
}

// byOperator orders two mutants by their operator.
func byOperator(one, other sample.Mutant) int {
	return cmp.Compare(one.Operator, other.Operator)
}

// truth is the population's census score, in percent, as the
// estimate computes it.
func (made clustered) truth() float64 {
	return float64(made.killed) / float64(made.counted) * 100
}
