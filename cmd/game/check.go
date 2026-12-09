package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/modules"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sticky"
	"github.com/janearc/puzzlemouth/pzm"
)

// needStack is the error for a config that describes no stack.
func needStack(cfg config.Config) error {
	if count.None(len(cfg.Stack()) + len(cfg.Includes())) {
		return fmt.Errorf("no stack described; add \"stack NAME " +
			"REF\" or \"include NAME REF\" lines to .game")
	}
	return nil
}

// hasGoMod is whether this tree is a go module: it has a go.mod.
func hasGoMod(here repo.Repo) bool {
	_, err := os.Stat(here.Path("go.mod"))
	return err == nil
}

// isStuck is whether this working tree holds a claim.
func isStuck(here repo.Repo) (bool, error) {
	_, stuck, err := sticky.Stuck(here.Dir())
	return stuck, err
}

// refuseStuck refuses a release of what, the flat tree or the stack,
// while this working tree holds a claim: it would carry a trace of it.
func refuseStuck(here repo.Repo, what string) error {
	stuck, err := isStuck(here)
	if err != nil {
		return err
	}
	if stuck {
		return fmt.Errorf("stuck: unstick first, so the %s this "+
			"release makes carries no trace of the claim", what)
	}
	return nil
}

// coverAsk is which of cover's reports a check was asked for.
type coverAsk struct {
	// report is the per-file report of what the tests ran.
	report bool
	// html is go's html report, written beside the profile.
	html bool
	// fresh runs the tests with -count=1, never from go's cache.
	fresh bool
	// measure runs the tests with a cover profile though no report is
	// asked for and no floor is set, for a caller that reads it.
	measure bool
	// stale runs only the packages whose tests need running. a fresh
	// check ignores it.
	stale bool
	// live reports progress for an interactive command.
	live bool
	// seal, when set, asks for the fingerprint's run: measured, the
	// packages with a current sealed entry not run, and what was said
	// and found kept in it for the release's fingerprint.
	seal *sealing
}

// coverWanted is the reports the call asks for. --html implies --cover.
func coverWanted(call pzm.Call) coverAsk {
	html := call.On("html")
	return coverAsk{report: html || call.On("cover"), html: html,
		stale: call.On("stale")}
}

// checkVerb is game check: check with the runner game uses for real,
// and the reports the call asks for. it ignores any words.
func checkVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	ask := coverWanted(call)
	ask.live = true
	return checkWith(here, cfg, nil, call.Out(), ask)
}

// check is checkWith with no report asked for.
func check(here repo.Repo, cfg config.Config, by runner,
	out io.Writer) error {
	return checkWith(here, cfg, by, out, coverAsk{})
}

// checkWith passes when the pre-build target passes, gofmt has nothing to
// say, vet and the tests pass, and, with a cover floor, every package
// reaches it. its exit code is the tests' own, never a pipe's. it runs go
// and gofmt with by, says what it found on out, and writes ask's reports.
//
// the tests run once. with a floor or a report asked for they run with a
// cover profile, and the floor and the reports read that run's.
//
// it waits for a tests lane first, since vet and the tests each build
// the module, and holds it to the end; and for the gpu lane after it,
// when the tests reach the GPU.
func checkWith(here repo.Repo, cfg config.Config, by runner,
	out io.Writer, ask coverAsk) error {
	if ask.live {
		out = &checkOutput{out: out}
	}
	done := checkProgress(out, ask.live, "preparing")
	if err := beforeBuilding(here, cfg, out); err != nil {
		done()
		return err
	}
	done()
	if !hasModules(here) {
		fmt.Fprintln(
			out,
			"check: no go.mod, so nothing for gofmt, vet or go "+
				"test; the test targets are the check here",
		)
		return nil
	}
	held, err := suiteLanes(here, cfg)
	if err != nil {
		return err
	}
	err = checkInLane(here, cfg, by, out, ask)
	letGo(held, err)
	return err
}

// checkInLane is check once it has its lane: gofmt, vet, the tests and
// the cover floor, in that order, the first to fail ending it. vet runs
// once in each module of the tree.
//
// gofmt formats rather than refuses: its format is no one's choice, so a
// file it would change is changed, named on out, and the check goes on.
func checkInLane(here repo.Repo, cfg config.Config, by runner,
	out io.Writer, ask coverAsk) error {
	mods := modulesToVet(here.Dir())
	done := checkProgress(out, ask.live, "formatting")
	command := by.command()
	// one gofmt for the tree, given the files the search for modules
	// would read, nested modules' among them; it is the one of the
	// newest go line among the modules, so it reads the newest syntax.
	gofmt := gofmtFor(newestGoDir(here.Dir(), mods), command, os.Stderr)
	said, err := formatGo(here.Dir(), gofmt, command)
	done()
	if err != nil {
		return err
	}
	if changed := strings.TrimSpace(said); changed != "" {
		fmt.Fprintf(out, "check: gofmt formatted %s\n",
			strings.ReplaceAll(changed, "\n", " "))
	}
	done = checkProgress(out, ask.live, "vetting")
	err = vetEach(here.Dir(), mods, command)
	done()
	if err != nil {
		return err
	}
	measured := ask.report || ask.measure ||
		count.Positive(cfg.CoverFloor())
	err = testedAndFiled(here.Dir(), cfg, by, out, os.Stderr, ask,
		measured)
	if err != nil {
		return err
	}
	return coverStep(here.Dir(), cfg, command, out, measured, ask)
}

// testedAndFiled keys the packages, runs the tests, and files what they
// said, as check does; what it could not file is said on errs.
func testedAndFiled(dir string, cfg config.Config, by runner,
	out, errs io.Writer, ask coverAsk, measured bool) error {
	found, err := modulesUnder(dir, nil)
	if err != nil {
		return err
	}
	done := checkProgress(out, ask.live, "recording test inputs")
	pending := beforeTestsOf(dir, found, cfg, by, measured, errs)
	done()
	err = ranOrSealed(dir, cfg, by.command(), out, errs, testRun{
		measured: measured, fresh: ask.fresh, modules: found,
		heard:  heardBy(pending, ask.seal),
		listed: staleLister(dir, found, cfg, pending, out, ask),
		live:   ask.live}, pending, ask.seal)
	done = checkProgress(out, ask.live, "recording test results")
	pending.file(time.Now(), errs)
	done()
	return cmp.Or(err, pending.skippedChanged(errs))
}

// coverStep is what check does with the profile the tests wrote, when
// they were measured: the reports asked for, then the floor. the html
// report is wanted most when a package is under the floor, so the floor's
// verdict is kept until it is written.
func coverStep(dir string, cfg config.Config, by runner, out io.Writer,
	measured bool, ask coverAsk) error {
	var files []covered
	if measured {
		var err error
		if files, err = profileFiles(dir); err != nil {
			return err
		}
	}
	if ask.report {
		// the floor decides what fails; the report only says.
		err := report(files, out)
		if err != nil && !errors.Is(err, errNotFull) {
			return err
		}
	}
	if ask.html {
		if err := coverGoHTML(dir, by, out); err != nil {
			return err
		}
	}
	return coverGate(dir, cfg, files, out)
}

// testGroup is the packages one go test is given, what it is called, and
// how many checks rapid makes of each property, none in a plain group.
type testGroup struct {
	name     string
	packages []string
	checks   int
	// timeout is the config's limit for go test; zero gives no flag.
	timeout time.Duration
	// module is the directory of the group's module from the repository
	// root, slash separated; empty for the root's own module.
	module string
	// dir is where the group's go test runs: its module's directory.
	dir string
	// top is the repository root as a whole path, which a nested
	// group's profile is written under.
	top string
}

// timeoutFlag is go test's flag for how long a test binary may run.
const timeoutFlag = "-timeout"

// rapidVariable is where rapid reads its count of checks. Defined by
// pgregory.net/rapid, beside its -rapid.checks flag.
const rapidVariable = "RAPID_CHECKS"

// unlinked is a name no package defines: -X on it changes no program,
// but it changes the test binary go keeps a cached result for.
const unlinked = "game.rapidChecks"

// nested is whether the group is of a module below the root.
func (group testGroup) nested() bool {
	return group.module != "" && group.module != modules.Root
}

// profile is where the group's cover profile is kept, from the
// repository root, before the groups' are merged into goProfile. a
// nested module's name is in it, so no two modules share one.
func (group testGroup) profile() string {
	if !group.nested() {
		return filepath.Join(goFolder, "go-"+group.name+".out")
	}
	return filepath.Join(goFolder,
		"go-"+moduleSlug(group.module)+"-"+group.name+".out")
}

// profileAt is the profile as go test is told it. the root's own groups
// run at the root and name it from there, as they always have. a nested
// group runs in its module, where a relative path would land under the
// module, so it is named by its whole path under the root.
func (group testGroup) profileAt() string {
	if !group.nested() {
		return group.profile()
	}
	return filepath.Join(group.top, group.profile())
}

// label is the group's name as check says it: with its module's
// directory before it, for a nested module.
func (group testGroup) label() string {
	if !group.nested() {
		return group.name
	}
	return group.module + " " + group.name
}

// command is the group's go test, as the program and its words: a cover
// profile when measured, -count=1 when fresh, and a group with checks
// given its count in rapid's variable, by env.
//
// rapid's -rapid.checks is not a flag go test caches, so a run given it
// is never cached, however little changed.
//
// rapid reads its variable as its package starts, before go test notes
// what a test reads, so a changed count there goes unseen: asked for 500
// checks, go gave back a pass taken at 10. the count is named in the
// link flags as well, and go keeps one result for each count.
func (group testGroup) command(measured, fresh bool) (string, []string) {
	args := []string{"test"}
	if count.Positive(int(group.timeout)) {
		args = append(args, timeoutFlag+"="+group.timeout.String())
	}
	if fresh {
		args = append(args, "-count=1")
	}
	if measured {
		args = append(args, "-coverprofile="+group.profileAt())
	}
	if count.None(group.checks) {
		return "go", append(args, group.packages...)
	}
	args = append(args, fmt.Sprintf("-ldflags=-X=%s=%d", unlinked,
		group.checks))
	named := fmt.Sprintf("%s=%d", rapidVariable, group.checks)
	words := append([]string{named, "go"}, args...)
	return "env", append(words, group.packages...)
}

// tests runs go test with by and says what it said on out. with `rapid
// checks N` in the config, the packages whose tests import
// pgregory.net/rapid run apart from the rest, with that many checks of
// each property.
//
// when measured, each group keeps a cover profile, and when all pass the
// profiles are merged into goProfile. go caches a run with -coverprofile
// and writes the profile again from the cache. fresh runs use -count=1.
//
// it tests the module at dir alone: a stack's modules are each given.
func tests(dir string, cfg config.Config, by runner, out io.Writer,
	measured, fresh bool) error {
	return testsFor(dir, cfg, by, out, testRun{measured: measured, fresh: fresh,
		heard:   func(string) {},
		modules: []modules.Module{{Rel: modules.Root}}})
}

// testRun is how testsFor runs the tests: measured, fresh, and who hears
// what each go test said.
type testRun struct {
	measured, fresh bool
	live            bool
	heard           func(said string)
	// listed is what each module's packages to run are asked of, in the
	// module's directory; nil is the ordinary listing.
	listed lister
	// modules is the modules whose tests run; nil is every module
	// under the directory, found.
	modules []modules.Module
}

// testsFor asks go to test each package of each module, in the module's
// directory. when fresh, -count=1 forces execution. heard is given what
// each go test said, failed or not.
func testsFor(dir string, cfg config.Config, by runner, out io.Writer,
	run testRun) error {
	done := checkProgress(out, run.live, "finding test packages")
	groups, err := groupsOf(dir, cfg, by, run)
	if err == nil && run.measured {
		err = readyProfiles(dir, groups)
	}
	done()
	if err != nil {
		return err
	}
	kept, failed := runGroups(groups, by, out, run)
	if failed != nil || !run.measured {
		return failed
	}
	return mergeInto(dir, kept)
}

// readyProfiles makes the folder the profiles go in and clears what an
// earlier run left there.
func readyProfiles(dir string, groups []testGroup) error {
	if err := makeProfileFolder(dir); err != nil {
		return err
	}
	return clearProfiles(dir, groups)
}

// runGroups runs each group that has packages, in its module's
// directory, whatever the others said, so every failure is seen, as one
// go test ./... would show them. the first failure of each module is
// kept, a nested one named by its directory, and all are returned.
func runGroups(groups []testGroup, by runner, out io.Writer,
	run testRun) ([]testGroup, error) {
	var kept []testGroup
	var failures []error
	failedIn := map[string]bool{}
	for _, group := range groups {
		if count.None(len(group.packages)) {
			continue
		}
		err := runGroup(group, by, out, run)
		if err != nil && !failedIn[group.module] {
			failedIn[group.module] = true
			failures = append(failures, inModule(group.module, err))
		}
		kept = append(kept, group)
	}
	return kept, joined(failures)
}

// runGroup is one group's go test, what it said given to run.heard and,
// unless live, said on out.
func runGroup(group testGroup, by runner, out io.Writer,
	run testRun) error {
	program, words := group.command(run.measured, run.fresh)
	if run.live {
		said, err := checkTestsLive(group.dir, program, out, group.label(),
			words...)
		run.heard(said)
		return err
	}
	said, err := by(group.dir, program, words...)
	run.heard(said)
	return sayTests(out, said, err)
}

// sayTests prints go test's lines, less the packages with no tests, and
// keeps its error.
func sayTests(out io.Writer, said string, err error) error {
	for _, line := range worthSaying(said) {
		fmt.Fprintln(out, line)
	}
	return err
}

// worthSaying returns go test's lines less the empty ones and the packages
// with no tests, and less the coverage go test adds to a line when it
// measures: the reports say that.
func worthSaying(out string) []string {
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line, _, _ = strings.Cut(line, "\tcoverage: ")
		if line != "" && !strings.Contains(line, "no test files") {
			lines = append(lines, line)
		}
	}
	return lines
}

// testable lists what go test is given, ./... unless rapid is asked for.
// then the packages whose tests import rapid directly go apart from the
// rest.
func testable(dir string, rapid bool, by runner) (plain,
	withRapid []string, err error) {
	if !rapid {
		return []string{"./..."}, nil, nil
	}
	out, err := by(
		dir,
		"go", "list", "-f",
		"{{.ImportPath}} {{.TestImports}} {{.XTestImports}}",
		"./...",
	)
	if err != nil {
		return nil, nil, err
	}
	plain, withRapid = splitRapid(out)
	return plain, withRapid, nil
}

// splitRapid reads go list's lines, a package and its test imports each,
// into the packages whose tests import rapid and the rest.
func splitRapid(listing string) (plain, withRapid []string) {
	for _, line := range strings.Split(strings.TrimSpace(listing), "\n") {
		path, imports, _ := strings.Cut(line, " ")
		switch {
		case path == "":
		case strings.Contains(imports, "pgregory.net/rapid"):
			withRapid = append(withRapid, path)
		default:
			plain = append(plain, path)
		}
	}
	return plain, withRapid
}

// gofmtFor is the gofmt of the toolchain that builds the module at dir.
// go switches to a newer toolchain when go.mod asks for one, and the
// gofmt on PATH does not follow it, so it cannot read the newer syntax.
// with no toolchain to ask, it is the gofmt on PATH.
func gofmtFor(dir string, by runner, errs io.Writer) string {
	root, err := by(dir, "go", "env", "GOROOT")
	if err != nil {
		fmt.Fprintf(errs, "check: go env GOROOT failed, so the "+
			"gofmt on PATH: %v\n", err)
		return "gofmt"
	}
	own := filepath.Join(strings.TrimSpace(root), "bin", "gofmt")
	if _, err := os.Stat(own); err != nil {
		return "gofmt"
	}
	return own
}
