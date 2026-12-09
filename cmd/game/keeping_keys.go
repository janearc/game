package main

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/mutants"
)

// moduleKeyed is the keys of every module under a directory: of each
// package by its directory from there, why a module could not be keyed
// by its directory, and the root module's own list for the filing of
// scores.
type moduleKeyed struct {
	byDir    map[string]keys.Key
	why      map[string]string
	root     []keys.Key
	rootFail error
}

// moduleKeys keys the packages of the module at dir and of every module
// nested under it, as check runs them, asking go by by. files are read
// from dir, so what a nested module links from the root is seen.
//
// a module that cannot be keyed is said by its directory, and the
// others still are.
func moduleKeys(dir string, cfg config.Config, by runner,
	measured bool) moduleKeyed {
	found := moduleKeyed{byDir: map[string]keys.Key{},
		why: map[string]string{}}
	mods, err := mutants.Modules(dir)
	if err != nil {
		found.why["."] = err.Error()
		return found
	}
	if !slices.Contains(mods, ".") {
		mods = append([]string{"."}, mods...)
	}
	for _, one := range keysEach(dir, moduleList(mods), cfg, by,
		measured) {
		rel, made, err := one.module.Rel, one.made, one.err
		if err != nil {
			found.why[rel] = err.Error()
			if rel == "." {
				found.rootFail = err
			}
			continue
		}
		if rel == "." {
			found.root = made
		}
		module := config.Module(filepath.Join(dir, rel))
		for _, key := range made {
			found.byDir[dirOfPackage(module, rel, key.Package)] = key
		}
	}
	return found
}

// dirOfPackage is the directory from the repository's root of a package
// of the module at rel, whose path is module.
func dirOfPackage(module, rel, pkg string) string {
	inner := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
	return filepath.ToSlash(filepath.Join(rel, inner))
}

// noKey is why a package has no key when its module was keyed and it is
// not among its keys.
const noKey = "no key was made for it"

// keyOf is the key of the package a mutant is in, or why it has none:
// its module could not be keyed, it is not among the keys, or it
// changed between keying and copying.
func (keep *keeping) keyOf(mutant mutants.Mutant) (keys.Key, string) {
	dir := filepath.ToSlash(filepath.Dir(mutant.File()))
	if why := keep.moved[dir]; why != "" {
		return keys.Key{}, why
	}
	if key, keyed := keep.byDir[dir]; keyed {
		return key, ""
	}
	return keys.Key{}, keep.whyUnkeyed(dir)
}

// movedWhy is why a package is neither filed nor reused when what was
// keyed is not what was copied.
const movedWhy = "its files changed between keying and copying"

// whyUnkeyed is why the package in dir has no key: what its nearest
// module's keying said, or noKey.
func (keep *keeping) whyUnkeyed(dir string) string {
	best, said := -1, noKey
	for rel, why := range keep.why {
		within := rel == "." || dir == rel || strings.HasPrefix(dir, rel+"/")
		if within && len(rel) > best {
			best, said = len(rel), why
		}
	}
	return said
}

// sayUnkeyedModules says, at the start, each module that could not be
// keyed, since nothing of it will be filed under a key.
func (keep *keeping) sayUnkeyedModules() {
	dirs := make([]string, 0, len(keep.why))
	for dir := range keep.why {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	for _, dir := range dirs {
		fmt.Fprintf(keep.errs, "mutants: module %s cannot be keyed: %s; "+
			"its outcomes are kept in the run's unkeyed file\n", dir,
			keep.why[dir])
	}
}

// keepUnkeyed keeps an outcome that has no key to go under in the run's
// own file, so a run's findings are not lost for want of one, and
// counts it. the first of each package is said on errs.
func (keep *keeping) keepUnkeyed(made mutants.Outcome, why string) {
	mutant := made.Mutant()
	dir := filepath.ToSlash(filepath.Dir(mutant.File()))
	keep.keepLine(dir, fmt.Sprintf("%-10s %s:%d %s\t%s", made.State(),
		mutant.File(), mutant.Line(), mutant.Name(), made.Failing()), why)
}

// storeFailed is told that the store would not take an outcome: it
// stops being asked, what follows goes to the run's unkeyed file, and
// that is said once.
func (keep *keeping) storeFailed(err error) {
	if keep.failed != "" {
		return
	}
	keep.failed = "the store stopped taking outcomes: " + err.Error()
	fmt.Fprintf(keep.errs, "mutants: %s; the rest are kept in the run's "+
		"unkeyed file\n", keep.failed)
}

// keepLine keeps one line of what a package found in the run's own
// file, and counts it against the package. the first of each package is
// said on errs.
func (keep *keeping) keepLine(dir, line, why string) {
	keep.lock.Lock()
	defer keep.lock.Unlock()
	if keep.unfiled[dir] == 0 {
		fmt.Fprintf(keep.errs, "mutants: %s is not filed under a key "+
			"(%s); its outcomes are kept in the run's unkeyed file\n",
			dir, why)
	}
	keep.unfiled[dir]++
	keep.unfiledW[dir] = why
	line += "\t[" + why + "]"
	if err := keep.store.AppendUnkeyed(keep.stamp, line); err != nil {
		fmt.Fprintf(keep.errs, "mutants: an outcome with no key was "+
			"lost: %v\n", err)
	}
}

// unfiledSaid is what the last line says of the outcomes that were not
// filed under a key: how many, which packages and why, and where they
// are kept. nothing when every outcome was filed.
func (keep *keeping) unfiledSaid() string {
	keep.lock.Lock()
	defer keep.lock.Unlock()
	total, dirs := 0, make([]string, 0, len(keep.unfiled))
	for dir, n := range keep.unfiled {
		total += n
		dirs = append(dirs, dir)
	}
	if total == 0 {
		return ""
	}
	slices.Sort(dirs)
	said := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		said = append(said, dir+", "+keep.unfiledW[dir])
	}
	return fmt.Sprintf("; %d outcomes not filed: %s; kept in %s", total,
		strings.Join(said, "; "), filepath.Join(keep.dir,
			evidence.ResultsFolder, "unkeyed", keep.stamp+".txt"))
}

// recheck keys the modules again once the tree is copied, and a package
// whose key is not the one it was keyed by before the copy was copied
// from other bytes than it was keyed from: nothing of it is filed or
// reused this run, and that is said.
func (keep *keeping) recheck() {
	if keep.rekey == nil {
		return
	}
	now, failed := keep.rekey()
	for dir, was := range keep.byDir {
		again, keyed := now[dir]
		if keyed && again.Sum == was.Sum {
			continue
		}
		cause := movedWhy
		if !keyed {
			cause = keep.whyAgain(dir, failed)
		}
		keep.moved[dir] = cause
		fmt.Fprintf(keep.errs, "mutants: %s: %s; none of its outcomes "+
			"are filed or reused this run\n", dir, cause)
	}
}

// whyAgain is why a package could not be keyed again after the copy:
// what its nearest module's keying said, or that it was not among the
// keys then.
func (keep *keeping) whyAgain(dir string, failed map[string]string) string {
	again := &keeping{why: failed}
	said := again.whyUnkeyed(dir)
	if said == noKey {
		return "it was not keyed again after the copy"
	}
	return "keying it again after the copy failed: " + said
}

// errNoOutcomes is why --again with no path has nothing to run.
var errNoOutcomes = errors.New("--again: no outcomes are filed for " +
	"these packages; run game mutants first, or name a report")

// survivors is the names of the mutants whose newest outcome, under any
// key the package has had, is survived, for --again with no path: a
// stopped short run does not hide the survivors of an older full one,
// and a mutant a later run killed is not one.
//
// it says how many came from which run. it is an error when none were
// filed at all.
func (keep *keeping) survivors() (map[string]bool, error) {
	again, seen := map[string]bool{}, false
	from := map[string]int{}
	done := map[string]bool{}
	for _, key := range keep.byDir {
		if done[key.Package] {
			continue
		}
		done[key.Package] = true
		filed, err := keep.store.AllOutcomes(key.Package)
		if err != nil && !evidence.IsWarning(err) {
			return nil, err
		}
		seen = seen || len(filed) > 0
		for _, made := range newestPerMutant(filed) {
			if made.State == "survived" {
				again[made.Name] = true
				from[made.Sum]++
			}
		}
	}
	if !seen {
		return nil, errNoOutcomes
	}
	keep.sayAgainFrom(len(again), from)
	return again, nil
}

// newestPerMutant is the newest outcome of each mutant by its identity,
// which tells two changes of the same text in one function apart, of
// equal times the one under the larger key.
//
// an outcome filed before identities were kept is known by its name.
// what is not a mutant's, the outcome that says a package could not be
// run, is left out.
func newestPerMutant(filed []evidence.Outcome) map[string]evidence.Outcome {
	newest := map[string]evidence.Outcome{}
	for _, made := range filed {
		who := cmp.Or(made.Identity, made.Name)
		have, there := newest[who]
		later := made.When.After(have.When) ||
			made.When.Equal(have.When) && made.Sum > have.Sum
		if made.Name != evidence.PackageName && (!there || later) {
			newest[who] = made
		}
	}
	return newest
}

// sayAgainFrom says how many survivors --again runs and from which
// runs, by the first eight characters of each run's key.
func (keep *keeping) sayAgainFrom(total int, from map[string]int) {
	sums := make([]string, 0, len(from))
	for sum := range from {
		sums = append(sums, sum)
	}
	slices.Sort(sums)
	said := make([]string, 0, len(sums))
	for _, sum := range sums {
		said = append(said, fmt.Sprintf("%d from run %.8s", from[sum], sum))
	}
	fmt.Fprintf(keep.errs, "mutants: --again runs %d survivors: %s\n",
		total, strings.Join(said, ", "))
}
