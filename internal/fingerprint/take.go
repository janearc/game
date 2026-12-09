package fingerprint

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/janearc/game/internal/modules"
)

// partition is the packages that are reused, with their entries, and
// those that run, sorted. a package is reused when it is keyed, its key
// is reusable, and its entry is filed at that key and verifies.
//
// an entry that cannot be read or does not verify is said on errs naming
// the package, and the package runs.
func partition(store *Store, plan Plan, errs io.Writer) (map[string]Entry,
	[]string) {
	reused := map[string]Entry{}
	var stale []string
	for _, pkg := range slices.Sorted(maps.Keys(plan.Keys)) {
		entry, ok, err := store.Get(pkg)
		if err != nil {
			fmt.Fprintf(errs, "fingerprint: not trusted, so run: %v\n",
				err)
		}
		keyed := plan.Keys[pkg]
		if err == nil && ok && !plan.Fresh && keyed.Reusable &&
			entry.Key == keyed.Sum {
			reused[pkg] = entry
			continue
		}
		stale = append(stale, pkg)
	}
	return reused, stale
}

// file puts a sealed entry for each package in ran that passed and whose
// key did not move, with the statements its files add up to. a package
// is not filed when go test did not say ok for it.
func file(store *Store, plan Plan, ran []string, covers []Cover,
	results []Result, errs io.Writer) {
	passed := map[string]bool{}
	for _, result := range results {
		passed[result.Dir] = result.Passed
	}
	var kept []string
	for _, pkg := range ran {
		if dir, _ := plan.packageDir(pkg); passed[dir] {
			kept = append(kept, pkg)
		}
	}
	if plan.Unmoved != nil {
		kept = plan.Unmoved(kept)
	}
	for _, pkg := range kept {
		dir, _ := plan.packageDir(pkg)
		entry := Entry{Package: pkg, Key: plan.Keys[pkg].Sum}
		for _, cover := range covers {
			if cover.Dir == dir {
				entry.Statements += cover.Statements
				entry.Covered += cover.Covered
			}
		}
		if err := store.Put(entry); err != nil {
			fmt.Fprintf(errs, "fingerprint: not filed: %v\n", err)
		}
	}
}

// reusedTook is what a timing says of a package that was not run, its
// entry being sealed and its key unchanged.
const reusedTook = "(sealed)"

// Keyed is one package's test key and whether an entry at it may be
// trusted: a key that cannot see an edit (a module outside the tree) is
// not reusable.
type Keyed struct {
	Sum      string
	Reusable bool
}

// Plan is what Take is told about the tree: the module's path, the key
// of every package that has tests,
// and whether to run everything.
type Plan struct {
	Module string
	// Modules is every module of a repository with nested ones, by which
	// a package's directory is named from the repository root. nil names
	// every package under Module, as a repository of one module is.
	Modules []modules.Module
	// Keys are by import path.
	Keys map[string]Keyed
	// Fresh runs every package whatever is sealed.
	Fresh bool
	// Unmoved is given packages that ran and says which of them still
	// have the key they were keyed with; an entry is filed only for
	// those. nil says all do.
	Unmoved func(packages []string) []string
}

// packageDir is the directory of a package of the plan: under Module,
// or from the repository root when the plan has Modules.
func (plan Plan) packageDir(importPath string) (string, bool) {
	if plan.Modules == nil {
		return dirOf(importPath, plan.Module)
	}
	return dirIn(importPath, plan.Modules)
}

// results is what go test said, read as the plan names packages.
func (plan Plan) results(said string) []Result {
	if plan.Modules == nil {
		return ParseResults(said, plan.Module)
	}
	return ParseResultsIn(said, plan.Modules)
}

// Tests runs go test, with coverage, over some packages and says what it
// said and the statements of each file the profile names. it is the seam
// the real go test sits behind.
type Tests interface {
	Run(packages []string) (said string, covers []Cover, err error)
}

// Taken is what Take found: the covers and results of every package, the
// ones that ran and the ones reused, and which were which.
type Taken struct {
	Covers  []Cover
	Results []Result
	Reused  []string
	Ran     []string
}

// Take gives each package with tests its entry or its run. a package whose
// entry is filed at its key, and verifies, is reused and not run; one
// with no entry, a changed key, or an entry that does not verify runs.
//
// an entry that is damaged or does not verify is said on errs, by
// package, before it does.
//
// the ones that run are run together, in one call to tests, which is not
// called at all when none is.
//
// what ran and passed is filed, sealed, for the packages whose key did not
// move. a store that cannot file is said on errs and fails nothing: the
// next run runs the package again.
func Take(store *Store, plan Plan, tests Tests, errs io.Writer) (Taken,
	error) {
	reused, stale := partition(store, plan, errs)
	var taken Taken
	for _, pkg := range slices.Sorted(maps.Keys(reused)) {
		entry := reused[pkg]
		dir, _ := plan.packageDir(pkg)
		taken.Covers = append(taken.Covers, Cover{Dir: dir,
			Statements: entry.Statements, Covered: entry.Covered})
		taken.Results = append(taken.Results, Result{Dir: dir,
			Passed: true, Took: reusedTook})
		taken.Reused = append(taken.Reused, pkg)
	}
	if len(stale) == 0 {
		return taken, nil
	}
	said, covers, err := tests.Run(stale)
	if err != nil {
		return taken, err
	}
	results := plan.results(said)
	taken.Covers = append(taken.Covers, covers...)
	taken.Results = append(taken.Results, results...)
	taken.Ran = stale
	file(store, plan, stale, covers, results, errs)
	return taken, nil
}
