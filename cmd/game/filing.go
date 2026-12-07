package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/mutants"
	"github.com/janearc/game/internal/sample"
)

// unknown is a cost or a coverage that is not known, as a record keeps
// it: negative.
const unknown = -1.0

// profileFlag is go test's flag for a cover profile. its value is a
// path, and a path that moves is no change to what the tests decide.
const profileFlag = "-coverprofile"

// coverageSaid and coverageEnd are around the percent go test adds to a
// package's line when it measures.
const (
	coverageSaid = "coverage: "
	coverageEnd  = "% of statements"
)

// reported is one package's ok or FAIL line from go test.
type reported struct {
	pkg    string
	passed bool
	// seconds is the run's cost; unknown when go gave it from its
	// cache or did not build it.
	seconds float64
	// coverage is percent of statements; unknown when not measured.
	coverage float64
}

// filing is what check files after its tests: the keys made before they
// ran, the go that ran them, and what go test said. again makes the keys
// a second time, after the tests, as the first were made.
//
// skipped is the packages check --stale did not run, as current. they
// are keyed again with the rest, since a skipped package is no less
// changeable than one that ran. the second keying is made once, and
// kept in after.
type filing struct {
	dir       string
	keyed     map[string]keys.Key
	goVersion string
	heard     []string
	again     func() ([]keys.Key, error)
	skipped   []string
	after     *keyedAfter
}

// keyedAfter is the second keying of a filing, kept so that filing and
// the check of what was skipped share one.
type keyedAfter struct {
	made []keys.Key
	err  error
}

// testsAsked is how check asks for a package's tests, as keys.For takes
// it: the plain group's go test words with the profile's path left out,
// the config's count of rapid checks, and no variables. status and check
// both key with it, so they make the same key for the same tree.
func testsAsked(cfg config.Config, measured bool) keys.Asked {
	_, words := testGroup{}.command(measured, false)
	flags := make([]string, count.Nothing, len(words))
	for _, word := range words {
		if strings.HasPrefix(word, profileFlag+"=") {
			word = profileFlag
		}
		flags = append(flags, word)
	}
	return keys.Asked{Flags: flags, RapidChecks: cfg.RapidChecks()}
}

// Key collection takes an optional runner. A native invocation streams the
// package graph; an injected runner supplies both graph and tool output.
func (by runner) keyLister() keys.Lister {
	if by == nil {
		return keys.Go()
	}
	return keys.Through(keys.Run(by))
}

func (by runner) command() runner {
	if by == nil {
		return run
	}
	return by
}

// testKeys is the key of every package of the module at dir that has
// tests, made as check runs them, asking go by by.
func testKeys(dir string, cfg config.Config, by runner,
	measured bool) ([]keys.Key, error) {
	return keys.For(os.DirFS(dir), by.keyLister(), dir,
		testsAsked(cfg, measured))
}

// reports is the packages go test said ok or FAIL of, in the order it
// said them.
func reports(said string) []reported {
	var got []reported
	for _, line := range strings.Split(said, "\n") {
		if one, ok := reportOf(line); ok {
			got = append(got, one)
		}
	}
	return got
}

// reportOf reads one line of go test: ok or FAIL, a tab, the package,
// then its time or (cached), then its coverage when measured. a package
// that did not build says so in brackets after its name.
//
// go writes a package's own line at the start of a line. an indented
// one is a test's log, a test that runs go test itself among them, and
// is not read: it is no result of the package it names.
func reportOf(line string) (reported, bool) {
	verdict, rest, _ := strings.Cut(line, "\t")
	if verdict != strings.TrimLeft(verdict, " \t") {
		return reported{}, false
	}
	verdict = strings.TrimRight(verdict, " ")
	fields := strings.Split(rest, "\t")
	pkg, _, _ := strings.Cut(fields[count.First], " ")
	if verdict != "ok" && verdict != "FAIL" || pkg == "" {
		return reported{}, false
	}
	got := reported{pkg: pkg, passed: verdict == "ok",
		seconds: unknown, coverage: unknown}
	for _, field := range fields[count.One:] {
		if took, ok := secondsOf(field); ok {
			got.seconds = took
		}
		if percent, ok := coverageOf(field); ok {
			got.coverage = percent
		}
	}
	return got, true
}

// secondsOf is the seconds in go test's time field, as go wrote them,
// and whether the field is one: a number and an s.
func secondsOf(field string) (float64, bool) {
	number, ended := strings.CutSuffix(field, "s")
	value, err := strconv.ParseFloat(number, 64)
	return value, ended && err == nil
}

// coverageOf is the percent in go test's coverage field, and whether
// the field is one and says a number.
func coverageOf(field string) (float64, bool) {
	percent, said := strings.CutPrefix(field, coverageSaid)
	percent, ended := strings.CutSuffix(percent, coverageEnd)
	if !said || !ended {
		return unknown, false
	}
	value, err := strconv.ParseFloat(percent, 64)
	return value, err == nil
}

// beforeTests keys the module's packages for filing, before the tests
// run. these keys say what the tests were meant to test: go compiles a
// package when its group starts, so they are not proof of what it
// tested.
//
// file keys the packages again after the tests and files a package
// only when its key did not move. keys that cannot be made are said on
// errs, and the filing then files nothing.
func beforeTests(dir string, cfg config.Config, by runner,
	measured bool, errs io.Writer) *filing {
	pending := &filing{dir: dir, keyed: map[string]keys.Key{},
		again: func() ([]keys.Key, error) {
			return testKeys(dir, cfg, by, measured)
		}}
	made, err := testKeys(dir, cfg, by, measured)
	if err == nil {
		asking := by.keyLister()
		pending.goVersion, err = asking.GoVersion(dir)
	}
	if err != nil {
		notFiled(errs, err)
		return pending
	}
	for _, key := range made {
		pending.keyed[key.Package] = key
	}
	return pending
}

// hear keeps what one go test said, to file after the tests.
func (pending *filing) hear(said string) {
	pending.heard = append(pending.heard, said)
}

// keyedAgain is the packages keyed a second time, after the tests, as
// again makes them: made once, and the same answer after. keyAgain
// gives it only when there is an again to ask.
func (pending *filing) keyedAgain() ([]keys.Key, error) {
	if pending.after == nil {
		made, err := pending.again()
		pending.after = &keyedAfter{made: made, err: err}
	}
	return pending.after.made, pending.after.err
}

// keyAgain is the way to key a second time that stillKeyed is given:
// nil when there is none, so that it says so.
func (pending *filing) keyAgain() func() ([]keys.Key, error) {
	if pending.again == nil {
		return nil
	}
	return pending.keyedAgain
}

// file files a record for each package go test reported that was keyed,
// at when. a pass is filed when its key is the same after the tests; a
// package whose key moved, or that is gone, is said on errs and not
// filed: it is stale or never tested next time, and runs.
//
// a failure is filed under the key made before the tests, moved or not
// and whether or not the keys can be made again. filing a failure can
// only make a package run, so it is always safe.
//
// keys that cannot be made again file no pass. a store that cannot be
// opened or written is said on errs; it never fails the check.
func (pending *filing) file(when time.Time, errs io.Writer) {
	var found []reported
	for _, said := range pending.heard {
		for _, one := range reports(said) {
			if _, keyed := pending.keyed[one.pkg]; keyed {
				found = append(found, one)
			}
		}
	}
	if count.None(len(found)) {
		return
	}
	found = pending.safe(onePerPackage(found), errs)
	if count.None(len(found)) {
		return
	}
	store, err := evidence.Open(pending.dir)
	if err != nil {
		notFiled(errs, err)
		return
	}
	defer store.Close()
	for _, one := range found {
		err := store.Put(evidence.Record{
			Key: pending.keyed[one.pkg], Passed: one.passed,
			Seconds: one.seconds, Coverage: one.coverage,
			Go: pending.goVersion, When: when,
		})
		if err != nil {
			notFiled(errs, err)
		}
	}
}

// onePerPackage is found with one report for each package, in the order
// the packages were first said. a package said both ok and FAIL failed,
// whichever came first, and is given the failing line's cost.
func onePerPackage(found []reported) []reported {
	var one []reported
	at := map[string]int{}
	for _, each := range found {
		seen, there := at[each.pkg]
		switch {
		case !there:
			at[each.pkg] = len(one)
			one = append(one, each)
		case one[seen].passed && !each.passed:
			one[seen] = each
		}
	}
	return one
}

// stillKeyed says which of pkgs kept the key they were keyed with: kept
// is those that did, moved the others in order, each once, a package
// gone from the keys made again among them.
//
// keyed is the keys made before, and again makes them a second time.
// when it cannot, or there is none, no package kept its key and the
// error says why.
func stillKeyed(keyed map[string]keys.Key,
	again func() ([]keys.Key, error),
	pkgs []string) (kept map[string]bool, moved []string, err error) {
	if again == nil {
		return nil, nil, errors.New("no way to key again")
	}
	after, err := again()
	if err != nil {
		return nil, nil, err
	}
	now := map[string]string{}
	for _, key := range after {
		now[key.Package] = key.Sum
	}
	kept = map[string]bool{}
	said := map[string]bool{}
	for _, pkg := range pkgs {
		if sum, there := now[pkg]; there && sum == keyed[pkg].Sum {
			kept[pkg] = true
		} else if !said[pkg] {
			said[pkg] = true
			moved = append(moved, pkg)
		}
	}
	return kept, moved, nil
}

// safe is the reports to file: every failure, in order, and the passes
// that unmoved keeps. the keys are made again only when there is a pass
// to ask of.
func (pending *filing) safe(found []reported,
	errs io.Writer) []reported {
	var failed, passed []reported
	for _, one := range found {
		if one.passed {
			passed = append(passed, one)
		} else {
			failed = append(failed, one)
		}
	}
	if count.None(len(passed)) {
		return failed
	}
	return slices.Concat(failed, pending.unmoved(passed, errs))
}

// unmoved is found less the packages whose key after the tests is not
// the key before them, each such package said once on errs. when the
// keys cannot be made again nothing is unmoved, and that is said.
func (pending *filing) unmoved(found []reported,
	errs io.Writer) []reported {
	pkgs := make([]string, count.Nothing, len(found))
	for _, one := range found {
		pkgs = append(pkgs, one.pkg)
	}
	same, moved, err := stillKeyed(pending.keyed, pending.keyAgain(),
		pkgs)
	if err != nil {
		notFiled(errs, fmt.Errorf("keys after the tests: %w", err))
		return nil
	}
	for _, pkg := range moved {
		notFiled(errs, fmt.Errorf("%s changed while its tests "+
			"ran", pkg))
	}
	var kept []reported
	for _, one := range found {
		if same[one.pkg] {
			kept = append(kept, one)
		}
	}
	return kept
}

// notFiled says on errs why a result was not filed.
func notFiled(errs io.Writer, err error) {
	fmt.Fprintf(errs, "check: not filed: %v\n", err)
}

// mutationFiling is what a mutants run files after it: the module the
// packages are under, and their keys, made before the run. again makes
// the keys a second time, after it.
type mutationFiling struct {
	dir, module string
	keyed       map[string]keys.Key
	again       func() ([]keys.Key, error)
	// byDir is the key of the packages of every module under dir, nested
	// ones included, by directory, and why is why a module has none.
	// rekey makes them again.
	byDir map[string]keys.Key
	why   map[string]string
	rekey func() (map[string]keys.Key, map[string]string)
}

// beforeMutants keys the module's packages for filing, as status keys
// them, before any mutant runs. these keys say what the run was meant
// to mutate.
//
// file keys the packages again after it and files a package only when
// its key did not move. keys that cannot be made are said on errs, and
// the filing then files nothing.
func beforeMutants(dir string, cfg config.Config, by runner,
	errs io.Writer) *mutationFiling {
	measured := count.Positive(cfg.CoverFloor())
	pending := &mutationFiling{dir: dir, module: config.Module(dir),
		keyed: map[string]keys.Key{},
		again: func() ([]keys.Key, error) {
			return testKeys(dir, cfg, by, measured)
		}}
	pending.rekey = func() (map[string]keys.Key, map[string]string) {
		again := moduleKeys(dir, cfg, by, measured)
		return again.byDir, again.why
	}
	found := moduleKeys(dir, cfg, by, measured)
	pending.byDir, pending.why = found.byDir, found.why
	if found.rootFail != nil {
		mutationNotFiled(errs, found.rootFail)
		return pending
	}
	for _, key := range found.root {
		pending.keyed[key.Package] = key
	}
	return pending
}

// file files each package's score that was keyed, has a result, and
// whose key is the same after the run, at when. a package whose key
// moved is said on errs and not filed.
//
// keys that cannot be made again file nothing. a store that cannot be
// opened or written is said on errs; it never fails the run.
func (pending *mutationFiling) file(scores []mutants.Score,
	when time.Time, errs io.Writer) {
	var found []evidence.Mutation
	for _, score := range scores {
		pkg := dirImportPath(pending.module, score.Dir())
		key, keyed := pending.keyed[pkg]
		if made, ok := mutationOf(key, score, when); keyed && ok {
			found = append(found, made)
		}
	}
	if count.None(len(found)) {
		return
	}
	found = pending.unmoved(found, errs)
	if count.None(len(found)) {
		return
	}
	store, err := evidence.Open(pending.dir)
	if err != nil {
		mutationNotFiled(errs, err)
		return
	}
	defer store.Close()
	for _, made := range found {
		if err := store.PutMutation(made); err != nil {
			mutationNotFiled(errs, err)
		}
	}
}

// unmoved is found less the packages whose key after the run is not
// the key before it, each such package said once on errs. when the keys
// cannot be made again nothing is unmoved, and that is said.
func (pending *mutationFiling) unmoved(found []evidence.Mutation,
	errs io.Writer) []evidence.Mutation {
	pkgs := make([]string, count.Nothing, len(found))
	for _, made := range found {
		pkgs = append(pkgs, made.Package)
	}
	same, moved, err := stillKeyed(pending.keyed, pending.again, pkgs)
	if err != nil {
		mutationNotFiled(errs, fmt.Errorf("keys after the run: %w",
			err))
		return nil
	}
	for _, pkg := range moved {
		mutationNotFiled(errs, fmt.Errorf("%s changed while its "+
			"mutants ran", pkg))
	}
	var kept []evidence.Mutation
	for _, made := range found {
		if same[made.Package] {
			kept = append(kept, made)
		}
	}
	return kept
}

// dirImportPath is the import path of a package of the module, by its
// directory from the module's root: the module's own for ".". unlike
// importPath it never reads a directory as a path already whole.
func dirImportPath(module, dir string) string {
	if dir == "." {
		return module
	}
	return module + "/" + filepath.ToSlash(dir)
}

// mutationOf is a package's score as the store files it under its key,
// and false when there is nothing to file: no mutant was killed or
// survived, or the run was cut short before the package stopped.
func mutationOf(key keys.Key, score mutants.Score,
	when time.Time) (evidence.Mutation, bool) {
	made := score.Estimate()
	stopped, ok := stoppedWords[score.Why()]
	if !ok || !count.Positive(made.Killed+made.Survived) {
		return evidence.Mutation{}, false
	}
	filed := evidence.Mutation{Package: key.Package, Sum: key.Sum,
		Score: made.Score, Low: made.Low, High: made.High,
		Run: made.Run, Total: made.Total, Survivors: made.Survived,
		Stopped: stopped, Sampled: score.Sampled(), When: when}
	if filed.Sampled {
		filed.Seed = made.Seed
	}
	return filed, true
}

// stoppedWords is why a package stopped as the store files it. Going is
// not a stop, and is not filed.
var stoppedWords = map[sample.Reason]string{
	sample.Every:    "every",
	sample.Interval: "interval",
	sample.Spent:    "spent",
}

// mutationNotFiled says on errs why a mutation result was not filed.
func mutationNotFiled(errs io.Writer, err error) {
	fmt.Fprintf(errs, "mutants: not filed: %v\n", err)
}
