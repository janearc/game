package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
)

// nothingRun is what check says when it has no go test to run.
const nothingRun = "check: nothing stale, so no go test run\n"

// fewNamed is how many skipped packages check --stale names; more are
// only counted.
const fewNamed = 5 // defined here: a line that still reads as one

// testedFormat is go list's words for the packages that have tests,
// each with its test imports, as testable asks. a package with none
// says nothing.
const testedFormat = "{{if or .TestGoFiles .XTestGoFiles}}" +
	"{{.ImportPath}} {{.TestImports}} {{.XTestImports}}{{end}}"

// lister is what testsFor asks for the packages to run, in the plain
// and the rapid group.
type lister func(dir string, rapid bool, by runner) (plain,
	withRapid []string, err error)

// staleFloor is the reason --stale runs all, or "" when it need not:
// a floor is judged on a whole run, and so is a report.
func staleFloor(floor, report bool) string {
	switch {
	case floor:
		return "a cover floor is set, which is judged on every package"
	case report:
		return "--cover reports on every package"
	}
	return ""
}

// passing is the packages keyed before the tests that have a passing
// record filed under that key. a store that cannot be opened is said on
// errs, and nothing passes; a record that cannot be read is not a pass.
//
// a key that holds a linked module outside the tree with no version
// cannot see an edit there, so what is filed under it is not trusted:
// the package is never in passing, and runs.
func (pending *filing) passing(errs io.Writer) map[string]bool {
	passed := map[string]bool{}
	store, err := evidence.Open(pending.dir)
	if err != nil {
		fmt.Fprintf(errs, "check: --stale: %v; running all\n", err)
		return passed
	}
	defer store.Close()
	for pkg, key := range pending.keyed {
		rec, filed, err := store.Get(pkg, key.Sum)
		if err != nil {
			fmt.Fprintf(errs, "check: --stale: %v\n", err)
			continue
		}
		passed[pkg] = filed && rec.Passed && !key.Unversioned()
	}
	return passed
}

// onlyStale is the lister of check --stale: the packages with tests
// less those with a passing record under their key now. what it leaves
// out is said on out. when go list names no package with tests it is
// the ordinary listing, so nothing is skipped on a guess.
func (pending *filing) onlyStale(module string, out,
	errs io.Writer) lister {
	return func(dir string, rapid bool, by runner) ([]string, []string,
		error) {
		listing, err := by(dir, "go", "list", "-f", testedFormat,
			"./...")
		if err != nil {
			return nil, nil, err
		}
		plain, withRapid := splitRapid(listing)
		if count.None(len(plain) + len(withRapid)) {
			return testable(dir, rapid, by)
		}
		if !rapid {
			plain, withRapid = slices.Concat(plain, withRapid), nil
		}
		passed := pending.passing(errs)
		var skipped []string
		plain, skipped = without(plain, passed, skipped)
		withRapid, skipped = without(withRapid, passed, skipped)
		pending.skipped = skipped
		saySkipped(out, module, skipped)
		if count.None(len(plain) + len(withRapid)) {
			fmt.Fprint(out, nothingRun)
		}
		return plain, withRapid, nil
	}
}

// errSkippedChanged is the error of a check that skipped a package as
// current and could not say it still was. the lines on errs say which.
var errSkippedChanged = errors.New("a package skipped as current " +
	"may have changed while the others ran")

// skippedChanged keys again the packages --stale did not run, and is
// errSkippedChanged when any is not as it was keyed before the tests,
// or is gone, one line on errs each. when the keys cannot be made again
// it fails the same way, with one line that says why.
//
// a check that skipped nothing says nothing and is nil.
//
// go would have run a skipped package that changed while the others ran,
// so a check that passed it as current has not said what is true.
func (pending *filing) skippedChanged(errs io.Writer) error {
	if count.None(len(pending.skipped)) {
		return nil
	}
	_, moved, err := stillKeyed(pending.keyed, pending.keyAgain(),
		pending.skipped)
	if err != nil {
		fmt.Fprintf(errs, "check: %d packages were not run as "+
			"current, and cannot be checked again: keys after "+
			"the tests: %v: run check again\n",
			len(pending.skipped), err)
		return errSkippedChanged
	}
	for _, pkg := range moved {
		fmt.Fprintf(errs, "check: %s was not run as current, and "+
			"changed while the others ran: run check again\n", pkg)
	}
	if count.None(len(moved)) {
		return nil
	}
	return errSkippedChanged
}

// without is pkgs less those that passed, the ones left out added to
// skipped.
func without(pkgs []string, passed map[string]bool,
	skipped []string) (kept, left []string) {
	for _, pkg := range pkgs {
		if passed[pkg] {
			skipped = append(skipped, pkg)
			continue
		}
		kept = append(kept, pkg)
	}
	return kept, skipped
}

// saySkipped says how many packages are not run, and their names when
// there are few. it says nothing for none.
func saySkipped(out io.Writer, module string, skipped []string) {
	if count.None(len(skipped)) {
		return
	}
	said := fmt.Sprintf("check: %d current, not run: go would give "+
		"them from its cache", len(skipped))
	if len(skipped) <= fewNamed {
		names := make([]string, count.Nothing, len(skipped))
		for _, pkg := range skipped {
			names = append(names, shortName(module, pkg))
		}
		slices.Sort(names)
		said += " (" + strings.Join(names, ", ") + ")"
	}
	fmt.Fprintln(out, said)
}

// staleLister is the lister check asks for with --stale, or nil for the
// ordinary run: when it was not asked for, when the run is fresh, or
// when it must run all, which it says why.
func staleLister(dir string, cfg config.Config, pending *filing,
	out io.Writer, ask coverAsk) lister {
	if !ask.stale || ask.fresh {
		return nil
	}
	floor := count.Positive(cfg.CoverFloor())
	if why := staleFloor(floor, ask.report); why != "" {
		fmt.Fprintf(out, "check: %s; running all\n", why)
		return nil
	}
	return pending.onlyStale(config.Module(dir), out, os.Stderr)
}
