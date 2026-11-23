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
	// check ignores it: its pass is a claim.
	stale bool
	// live reports progress for an interactive command.
	live bool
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
	return checkWith(here, cfg, run, call.Out(), ask)
}

// check is checkWith with no report asked for.
func check(here repo.Repo, cfg config.Config, by runner,
	out io.Writer) error {
	return checkWith(here, cfg, by, out, coverAsk{})
}

// checkFresh is check with the tests run fresh, for a release's checks
// and verify, whose pass is a claim.
func checkFresh(here repo.Repo, cfg config.Config, by runner,
	out io.Writer) error {
	return checkWith(here, cfg, by, out, coverAsk{fresh: true})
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
	if !hasGoMod(here) {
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
// the cover floor, in that order, the first to fail ending it.
//
// gofmt formats rather than refuses: its format is no one's choice, so a
// file it would change is changed, named on out, and the check goes on.
func checkInLane(here repo.Repo, cfg config.Config, by runner,
	out io.Writer, ask coverAsk) error {
	done := checkProgress(out, ask.live, "formatting")
	gofmt := gofmtFor(here.Dir(), by, os.Stderr)
	said, err := by(here.Dir(), gofmt, "-l", "-w", ".")
	done()
	if err != nil {
		return err
	}
	if changed := strings.TrimSpace(said); changed != "" {
		fmt.Fprintf(out, "check: gofmt formatted %s\n",
			strings.ReplaceAll(changed, "\n", " "))
	}
	done = checkProgress(out, ask.live, "vetting")
	_, err = by(here.Dir(), "go", "vet", "./...")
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
	return coverStep(here.Dir(), cfg, by, out, measured, ask)
}

// testedAndFiled keys the packages, runs the tests, and files what they
// said, as check does; what it could not file is said on errs.
func testedAndFiled(dir string, cfg config.Config, by runner,
	out, errs io.Writer, ask coverAsk, measured bool) error {
	done := checkProgress(out, ask.live, "recording test inputs")
	pending := beforeTests(dir, cfg, by, measured, errs)
	done()
	err := testsFor(dir, cfg, by, out, testRun{
		measured: measured, fresh: ask.fresh, heard: pending.hear,
		listed: staleLister(dir, cfg, pending, out, ask), live: ask.live})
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
}

// timeoutFlag is go test's flag for how long a test binary may run.
const timeoutFlag = "-timeout"

// rapidVariable is where rapid reads its count of checks. Defined by
// pgregory.net/rapid, beside its -rapid.checks flag.
const rapidVariable = "RAPID_CHECKS"

// unlinked is a name no package defines: -X on it changes no program,
// but it changes the test binary go keeps a cached result for.
const unlinked = "game.rapidChecks"

// profile is where the group's cover profile is kept, before the groups'
// are merged into goProfile.
func (group testGroup) profile() string {
	return filepath.Join(goFolder, "go-"+group.name+".out")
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
		args = append(args, "-coverprofile="+group.profile())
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
// profiles are merged into goProfile. -count=1 is not given: go caches a
// run with -coverprofile and writes the profile again from the cache, so
// a cached pass costs nothing.
func tests(dir string, cfg config.Config, by runner, out io.Writer,
	measured bool) error {
	return testsFor(dir, cfg, by, out, testRun{measured: measured,
		heard: func(string) {}})
}

// testRun is how testsFor runs the tests: measured, fresh, and who hears
// what each go test said.
type testRun struct {
	measured, fresh bool
	live            bool
	heard           func(said string)
	// listed is what the packages to run are asked of; nil is the
	// ordinary listing.
	listed lister
}

// testsFor is tests, run fresh with -count=1 when fresh, as a release's
// check and verify do: their pass is a claim, never a cached one. heard
// is given what each go test said, failed or not.
func testsFor(dir string, cfg config.Config, by runner, out io.Writer,
	run testRun) error {
	measured, fresh := run.measured, run.fresh
	withRapid := count.Positive(cfg.RapidChecks())
	list := testable
	if run.listed != nil {
		list = run.listed
	}
	done := checkProgress(out, run.live, "finding test packages")
	plain, rapid, err := list(dir, withRapid, by)
	if err != nil {
		done()
		return err
	}
	groups := []testGroup{
		{name: "rapid", packages: rapid, checks: cfg.RapidChecks(),
			timeout: cfg.Timeout()},
		{name: "plain", packages: plain, timeout: cfg.Timeout()},
	}
	if measured {
		err := makeProfileFolder(dir)
		if err != nil {
			done()
			return err
		}
		if err := clearProfiles(dir, groups); err != nil {
			done()
			return err
		}
	}
	done()
	// every group runs whatever the others said, so every failure is
	// seen, as one go test ./... would show them.
	var failed error
	var kept []testGroup
	for _, group := range groups {
		if count.None(len(group.packages)) {
			continue
		}
		program, words := group.command(measured, fresh)
		var said string
		var err error
		if run.live {
			said, err = checkTestsLive(dir, program, out, group.name, words...)
		} else {
			said, err = by(dir, program, words...)
		}
		run.heard(said)
		if run.live {
			failed = cmp.Or(failed, err)
		} else {
			failed = cmp.Or(failed, sayTests(out, said, err))
		}
		kept = append(kept, group)
	}
	if failed != nil || !measured {
		return failed
	}
	return mergeInto(dir, kept)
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
