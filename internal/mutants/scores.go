package mutants

import (
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// Score is one package's mutation score as a run left it: its estimate,
// why it stopped, and whether it was a sample. A census's estimate is
// exact once every mutant ran, its low and high the score.
type Score struct {
	dir     string
	made    sample.Estimate
	why     sample.Reason
	sampled bool
}

// NewScore is the score of the package in dir: its estimate, why it
// stopped, and whether it was a sample.
func NewScore(dir string, made sample.Estimate, why sample.Reason,
	sampled bool) Score {
	return Score{dir: dir, made: made, why: why, sampled: sampled}
}

// Dir is the package's directory from the root.
func (score Score) Dir() string { return score.dir }

// Estimate is the score, its interval, and what it was made from.
func (score Score) Estimate() sample.Estimate { return score.made }

// Why is why the package stopped, or Going when the run was cut short
// before it did.
func (score Score) Why() sample.Reason { return score.why }

// Sampled is whether the score is a sample's.
func (score Score) Sampled() bool { return score.sampled }

// Scores is each package's score, in the order the run met them. A
// bench has none.
func (found Report) Scores() []Score { return found.scores }

// tallied is one package's census: its directory, and its mutants
// killed, survived, run and in all.
type tallied struct {
	dir                          string
	killed, survived, run, total int
}

// placed is the package of each kept mutant, by its place in the
// directories, and the directories in the order the mutants meet them.
func placed(kept []work) ([]int, []string) {
	in := make([]int, len(kept))
	places := map[string]int{}
	var dirs []string
	for index, job := range kept {
		at, seen := places[job.in.dir]
		if !seen {
			at = len(dirs)
			places[job.in.dir] = at
			dirs = append(dirs, job.in.dir)
		}
		in[index] = at
	}
	return in, dirs
}

// counting is the census over the kept mutants, tallying each package's
// fates as a sample would count them.
func counting(kept []work, letBy map[string]string) *census {
	in, dirs := placed(kept)
	every := &census{total: len(kept), letBy: letBy, in: in}
	for _, dir := range dirs {
		every.packages = append(every.packages, tallied{dir: dir})
	}
	for _, at := range in {
		every.packages[at].total++
	}
	return every
}

// fateOf is a mutant's outcome as a score counts it: killed and
// survived in the score, and everything else outside it.
//
// A mutant that timed out under its package's measured limit counts as
// killed: the tests noticed, and the report still says it timed out. A
// survivor a reason lets by is outside, as it is equivalent. False when
// it did not run.
func fateOf(outcome Outcome, letBy map[string]string) (sample.Fate, bool) {
	switch outcome.state {
	case "stopped":
		return sample.Outside, false
	case "killed", "timed out":
		return sample.Killed, true
	case "survived":
		if letBy[outcome.mutant.Name()] == "" {
			return sample.Survived, true
		}
	}
	return sample.Outside, true
}

// scores is each package's census: exact once every mutant ran, and
// Going when the run was cut short before.
func (every *census) scores() []Score {
	var out []Score
	for _, in := range every.packages {
		made := sample.Estimate{Killed: in.killed,
			Survived: in.survived, Run: in.run, Total: in.total}
		why := sample.Going
		if in.run == in.total {
			why = sample.Every
		}
		if counted := in.killed + in.survived; count.Positive(counted) {
			exact := float64(in.killed) / float64(counted) * hundred
			made.Score, made.Low, made.High = exact, exact, exact
		}
		out = append(out, Score{dir: in.dir, made: made, why: why})
	}
	return out
}

// hundred is how many points the whole is, defined as a hundred.
const hundred = 100

// scores is each package's estimate and why it stopped.
func (made *sampling) scores() []Score {
	var out []Score
	for _, in := range made.packages {
		out = append(out, Score{dir: in.dir, made: in.draw.Estimate(),
			why: made.reasonOf(in), sampled: true})
	}
	return out
}
