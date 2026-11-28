package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/mutants"
)

// keeping is what a mutants run keeps its outcomes by: the store they
// are filed in, the keys of the packages of every module, made before
// any mutant ran, and how many were filed and reused. a mutant is filed
// under the key of its package, and its own sum under that key.
type keeping struct {
	store *evidence.Store
	dir   string
	// byDir is the key of each package, by its directory from dir, and
	// why is why a module could not be keyed, by its directory.
	byDir map[string]keys.Key
	why   map[string]string
	// rekey keys the modules again, after the tree is copied.
	rekey func() (map[string]keys.Key, map[string]string)
	// stamp names the file of this run's outcomes that had no key.
	stamp string
	errs  io.Writer
	now   func() time.Time
	// report is the report file the run was asked to write, if any.
	report string
	// outside is the digest of what lies beside the tree, which the
	// tests' key does not see, added to each mutant's sum.
	outside string
	// failed is why the store stopped taking outcomes, after its first
	// error; what follows goes to the run's unkeyed file.
	failed string
	filed  atomic.Int64
	reused atomic.Int64
	// the rest are guarded by the lock: what could not be keyed or was
	// keyed from other bytes than were copied, by directory, and why.
	lock     sync.Mutex
	moved    map[string]string
	unfiled  map[string]int
	unfiledW map[string]string
}

// keepingIn is the keeping of a run over the repository in dir, with
// the keys it made before any mutant ran. what it says goes to errs.
func keepingIn(pending *mutationFiling, errs io.Writer) (*keeping, error) {
	store, err := evidence.Open(pending.dir)
	if err != nil {
		return nil, err
	}
	now := time.Now
	return &keeping{store: store, dir: pending.dir, byDir: pending.byDir,
		why: pending.why, rekey: pending.rekey,
		stamp: now().UTC().Format(unkeyedStamp), errs: errs, now: now,
		moved: map[string]string{}, unfiled: map[string]int{},
		unfiledW: map[string]string{}}, nil
}

// unkeyedStamp names a run's file of unkeyed outcomes by its start.
const unkeyedStamp = "20060102T150405.000000Z"

// close closes the store.
func (keep *keeping) close() error {
	return keep.store.Close()
}

// keepingOutcomes makes the run's keeping from its keys and gives the
// options what they need to file and reuse.
//
// with --again, with or without a path, the named mutants run again
// whatever is filed, and a bare --again names the survivors the store
// has. a bench runs no mutant, and keeps nothing.
func keepingOutcomes(pending *mutationFiling, told mutantArgs,
	opts mutants.Options, errs io.Writer) (*keeping, mutants.Options, error) {
	if pending == nil {
		return nil, opts, nil
	}
	keep, err := keepingIn(pending, errs)
	if err != nil {
		return nil, opts, err
	}
	keep.report = told.report
	keep.sayUnkeyedModules()
	if told.newest {
		again, err := keep.survivors()
		if err != nil {
			return nil, opts, errors.Join(err, keep.close())
		}
		opts = opts.OnlyAgain(again)
	}
	opts = opts.Filing(keep.file).Unrunning(keep.unrun).
		Outside(keep.beside).Copied(keep.recheck)
	if !told.againing() {
		opts = opts.Knowing(keep.know).Reusing(keep.reusing)
	}
	return keep, opts, nil
}

// beside is told the digest of what lies beside the tree. when it
// could not be made, or the workers' copies do not agree, no key can
// name what ran: every package is treated as moved, and that is said.
func (keep *keeping) beside(digest string, err error) {
	keep.outside = digest
	if err == nil {
		return
	}
	why := "what lies beside the tree could not be keyed: " + err.Error()
	for dir := range keep.byDir {
		keep.moved[dir] = why
	}
	fmt.Fprintf(keep.errs, "mutants: %s; no outcome is filed or reused "+
		"this run\n", why)
}

// sumOf is the mutant's sum under a key, and under what lies beside
// the tree, which the key does not hold.
func (keep *keeping) sumOf(mutant mutants.Mutant, key keys.Key) string {
	return mutant.Sum(key.Sum + keep.outside)
}

// file files an outcome the moment its mutant finishes. the first
// failure is said once on errs, and the run goes on without filing.
// an outcome with no key to go under is kept in the run's own file.
func (keep *keeping) file(made mutants.Outcome) {
	mutant := made.Mutant()
	key, why := keep.keyOf(mutant)
	if why != "" {
		keep.keepUnkeyed(made, why)
		return
	}
	if keep.failed != "" {
		keep.keepUnkeyed(made, keep.failed)
		return
	}
	written, err := keep.store.FileOutcome(evidence.Outcome{
		Package: key.Package, Sum: key.Sum, Mutant: keep.sumOf(mutant, key),
		Identity: mutant.Identity(), Name: mutant.Name(),
		File: mutant.File(), Line: mutant.Line(), State: made.State(),
		Failing: made.Failing(), When: keep.now()})
	if err != nil {
		keep.storeFailed(err)
		keep.keepUnkeyed(made, keep.failed)
		return
	}
	if written {
		keep.filed.Add(1)
	}
}

// reusing is told how many of the run's mutants have an outcome filed
// that stands for a run of them.
func (keep *keeping) reusing(reused int) {
	keep.reused.Store(int64(reused))
}

// unrun files that a package's unchanged suite could not be run, and
// why, as an outcome named for the package and not a mutant, so status
// can say it. it is filed under the package's key.
func (keep *keeping) unrun(dir, why string) {
	key, keyed := keep.byDir[dir]
	line := fmt.Sprintf("%-10s %s\t%s", "broken", dir, why)
	switch {
	case !keyed:
		keep.keepLine(dir, line, keep.whyUnkeyed(dir))
		return
	case keep.moved[dir] != "":
		keep.keepLine(dir, line, keep.moved[dir])
		return
	case keep.failed != "":
		keep.keepLine(dir, line, keep.failed)
		return
	}
	written, err := keep.store.FileOutcome(evidence.Outcome{
		Package: key.Package, Sum: key.Sum,
		Mutant:   evidence.PackageMutant(key.Sum, dir),
		Identity: evidence.PackageName,
		Name:     evidence.PackageName, File: dir, State: "broken",
		Failing: why, When: keep.now()})
	if err != nil {
		keep.storeFailed(err)
		keep.keepLine(dir, line, keep.failed)
		return
	}
	if written {
		keep.filed.Add(1)
	}
}

// know is the outcome filed under the mutant's package's key that a
// run may take in place of running it: killed, timed out, survived or
// unbuildable. a timed out outcome is reused until the key moves.
func (keep *keeping) know(mutant mutants.Mutant) (mutants.Outcome, bool) {
	key, why := keep.keyOf(mutant)
	if why != "" {
		return mutants.Outcome{}, false
	}
	filed, found, err := keep.store.GetOutcome(key.Package, key.Sum,
		keep.sumOf(mutant, key))
	if err != nil || !found || !evidence.Reusable(filed.State) {
		return mutants.Outcome{}, false
	}
	return mutants.NewOutcome(mutant, filed.State, filed.Failing), true
}

// last is the line a run ends on: where its outcomes are, and how many
// were filed and reused, the outcomes that had no key and where they
// are kept, and the report file when one was asked for.
func (keep *keeping) last() string {
	line := fmt.Sprintf("outcomes: %s (%d filed, %d reused)",
		filepath.Join(keep.dir, evidence.ResultsFolder),
		keep.filed.Load(), keep.reused.Load())
	line += keep.unfiledSaid()
	if keep.report != "" {
		line += "; report: " + keep.report
	}
	return line
}

// finish says the last line on out and closes the store. a run that
// keeps nothing says and closes nothing.
func (keep *keeping) finish(out io.Writer) error {
	if keep == nil {
		return nil
	}
	fmt.Fprintln(out, keep.last())
	return keep.close()
}
