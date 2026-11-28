package mutants

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
)

// stoppedState is the state of a mutant a run was cancelled before.
// it is no outcome, and is never filed.
const stoppedState = "stopped"

// nul ends each word that goes into a mutant's sum, so that where one
// word ends and the next begins is part of what is summed.
const nul = "\x00"

// Sum is the mutant's sum under a package's test key sum: the sha256
// of that sum, the mutant's file, function, the text it changes and
// what it changes it to.
//
// it ends with the sha256 of the mutated file's whole source, with the
// change in it, as the run made it from the bytes it read at its start.
//
// two changes of the same text in one function leave two different
// sources, so they are two sums.
//
// the line is not in it, since it moves whenever anything above it
// does. the test key holds everything that decides what the package's
// tests do, and the rest is which change was made to which bytes.
func (mutant Mutant) Sum(testSum string) string {
	source := sha256.Sum256(mutant.source)
	words := []string{testSum, mutant.file, mutant.function,
		mutant.before, mutant.after, hex.EncodeToString(source[:])}
	sum := sha256.New()
	for _, word := range words {
		sum.Write([]byte(word + nul))
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// Filing is the options giving filed every mutant's outcome as it
// finishes, but a stopped mutant's, which is none. A caller keeps them,
// so a run killed outright has left every outcome it finished.
func (asked Options) Filing(filed func(Outcome)) Options {
	asked.filed = filed
	return asked
}

// Knowing is the options giving known the mutants' outcomes from an
// earlier run. an outcome of a state that decides something stands for
// a run of its mutant, a timeout among them; broken runs again.
func (asked Options) Knowing(known func(Mutant) (Outcome, bool)) Options {
	asked.known = known
	return asked
}

// Reusing is the options telling reused, once the mutants to run are
// known, how many of them have an outcome known that stands for a run.
func (asked Options) Reusing(reused func(int)) Options {
	asked.reused = reused
	return asked
}

// preview says how many of the kept mutants have an outcome that
// stands, and how many are left to run, and tells the caller.
func (asked Options) preview(kept []work) {
	if asked.known == nil {
		return
	}
	reused := 0
	for _, job := range kept {
		if _, standing := asked.standing(job.mutant); standing {
			reused++
		}
	}
	asked.say("reused %d, running %d", reused, len(kept)-reused)
	if asked.reused != nil {
		asked.reused(reused)
	}
}

// Unrunning is the options giving gaveUp each package whose unchanged
// suite could not be run, and why, as it is found out. A caller keeps
// it, so a run that learned only that has left it.
func (asked Options) Unrunning(gaveUp func(dir, why string)) Options {
	asked.gaveUp = gaveUp
	return asked
}

// brokenLine is a package that could not be run as the report carries
// it: the state, the package and why.
func brokenLine(dir, why string) string {
	return fmt.Sprintf("%-10s %s: %s", "broken", dir, why)
}

// unrun tells the recorder and the caller that a package could not be
// run, so a report is never empty when something happened.
func (asked Options) unrun(dir, why string) {
	if asked.recorded != nil {
		asked.recorded(brokenLine(dir, why))
	}
	if asked.gaveUp != nil {
		asked.gaveUp(dir, why)
	}
}

// goTimedOut is the line go test prints when its own time limit ends
// the tests.
var goTimedOut = regexp.MustCompile(`panic: test timed out after \S+`)

// unchangedFailure is why a package's unchanged suite could not be
// run, said as it is: go test's own time limit, the tests that failed
// named from its FAIL lines, a build that failed, or else the first
// line go printed that is not a heading or a linker warning.
func unchangedFailure(output []byte, err error) string {
	var tests []string
	named := failedTest.SubexpIndex("test")
	for _, match := range failedTest.FindAllSubmatch(output, every) {
		tests = append(tests, string(match[named]))
	}
	switch {
	case goTimedOut.Match(output):
		return "the unchanged suite ran past go test's own time " +
			"limit: " + string(goTimedOut.Find(output))
	case count.Positive(len(tests)):
		return "the unchanged tests fail: " + strings.Join(tests, ", ")
	case bytes.Contains(output, []byte("[build failed]")) ||
		bytes.Contains(output, []byte("[setup failed]")):
		return "the unchanged package did not build: " +
			firstLine(output, err)
	}
	return firstLine(output, err)
}

// timeoutFloor is the least a mutant's measured timeout is: a mutant is
// built again, and go test takes a moment to start, so a suite that
// takes a tenth of a second does not give a mutant a fifth of one. It
// is defined here: a judgement, not a rule of go test.
const timeoutFloor = 10 * time.Second

// limited is ctx bounded by buildTimes times the timeout, and ctx
// itself with nothing to cancel when there is no timeout.
func limited(ctx context.Context, timeout time.Duration) (context.Context,
	context.CancelFunc) {
	if timeout <= noDuration {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, buildTimes*timeout)
}

// limitOf is how long the tests of a mutant in a package may run: the
// timeout the run was given, or the one measured for the package.
func (asked Options) limitOf(dir string) time.Duration {
	if asked.timeout > noDuration {
		return asked.timeout
	}
	return asked.limits[dir]
}

// measured is the options with each package's mutant timeout set to
// suiteMargin times the time its unchanged suite took, and not less
// than timeoutFloor, and says each. A run that was given a timeout
// has none measured.
func (asked Options) measured(suites []Suite) Options {
	asked.limits = map[string]time.Duration{}
	for _, suite := range suites {
		limit := max(suiteMargin*suite.took, timeoutFloor)
		asked.limits[suite.dir] = limit
		asked.say("mutant timeout: %s %s, %d times its suite of %s",
			suite.dir, About(limit), suiteMargin, About(suite.took))
	}
	return asked
}

// standing is the outcome that stands for a run of the mutant, if one
// is known and decides something.
func (asked Options) standing(mutant Mutant) (Outcome, bool) {
	if asked.known == nil {
		return Outcome{}, false
	}
	made, known := asked.known(mutant)
	made.mutant = mutant
	return made, known && evidence.Reusable(made.state)
}
