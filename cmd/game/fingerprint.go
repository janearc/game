package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/fingerprint"
	"github.com/janearc/game/internal/modules"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// aboutFingerprint is what fingerprint does, for the refusal of a word it
// does not take.
const aboutFingerprint = "runs the tests with coverage, as game check " +
	"--cover does, except the packages whose sealed entry is current, " +
	"and prints what this tree is made of"

// errNoModule is a fingerprint asked of a tree with no go.mod: it is a
// fingerprint of Go packages.
var errNoModule = errors.New("fingerprint: no go.mod, so no Go packages " +
	"to take a fingerprint of")

// sealing is what a run that makes a fingerprint keeps: what each go test
// said, and what Take found, when the packages were taken by their
// entries. a pointer to it in a coverAsk or a releaseCheckAsk asks for
// the fingerprint's run.
type sealing struct {
	heard []string
	taken *fingerprint.Taken
	// taking, when a test gives it, runs once the fingerprint is taken
	// and before the tree is looked at again; nil in every release.
	taking func()
}

// fingerprintVerb is game fingerprint: the tests run with coverage, the
// way a release runs them, a package whose sealed entry is current not
// run, and the fingerprint of the tree as it is printed. what ran is
// sealed for next time; no fingerprint is filed.
func fingerprintVerb(here repo.Repo, cfg config.Config,
	call pzm.Call) error {
	if count.Positive(len(call.Args())) {
		return fmt.Errorf("fingerprint takes no words: it %s",
			aboutFingerprint)
	}
	made, err := fingerprintRun(here, cfg, nil, call.Out(), os.Stderr)
	if err != nil {
		return err
	}
	_, err = io.WriteString(call.Out(), made.Text())
	return err
}

// fingerprintRun runs the tests of the tree as check --cover does, in a
// tests lane, less the packages with a current sealed entry, and takes
// the fingerprint.
//
// a failing test is an error and what go test said is told on out: there
// is no fingerprint of a tree whose tests fail. what is not trusted, and
// what is not run, is said on errs.
func fingerprintRun(here repo.Repo, cfg config.Config, by runner,
	out, errs io.Writer) (fingerprint.Fingerprint, error) {
	if !hasModules(here) {
		return fingerprint.Fingerprint{}, errNoModule
	}
	found, err := modulesUnder(here.Dir(), nil)
	if err != nil {
		return fingerprint.Fingerprint{}, err
	}
	held, err := suiteLanes(here, cfg)
	if err != nil {
		return fingerprint.Fingerprint{}, err
	}
	var said bytes.Buffer
	seal := &sealing{}
	err = fingerprintTests(here.Dir(), cfg, by, &said, errs,
		testRun{measured: true, modules: found}, seal)
	letGo(held, err)
	if err != nil {
		_, _ = io.Copy(out, &said)
		return fingerprint.Fingerprint{}, err
	}
	return fingerprintOf(here, seal)
}

// fingerprintTests keys the packages, runs the tests as ranOrSealed
// does, and files what they said, as fingerprint does.
func fingerprintTests(dir string, cfg config.Config, by runner, said,
	errs io.Writer, ask testRun, seal *sealing) error {
	pending := beforeTestsOf(dir, ask.modules, cfg, by, true, errs)
	ask.heard = heardBy(pending, seal)
	err := ranOrSealed(dir, cfg, by.command(), said, errs, ask, pending,
		seal)
	pending.file(time.Now(), errs)
	return cmp.Or(err, pending.skippedChanged(errs))
}

// heardBy is who hears what each go test said: the filing, and the
// fingerprint's run when it has one.
func heardBy(pending *filing, seal *sealing) func(said string) {
	return func(said string) {
		pending.hear(said)
		if seal != nil {
			seal.heard = append(seal.heard, said)
		}
	}
}

// ranOrSealed runs the tests, taking a package from its sealed entry
// when the run is for a fingerprint, is not fresh, has no cover floor
// (which is judged on every package) and the packages could be keyed.
//
// otherwise it is the ordinary run, and the fingerprint is made of the
// whole profile. every module's packages are keyed, so a repository of
// nested modules is taken by its entries too, named from its root.
func ranOrSealed(dir string, cfg config.Config, by runner, out,
	errs io.Writer, ask testRun, pending *filing, seal *sealing) error {
	if seal == nil || !ask.measured || count.None(len(pending.keyed)) ||
		count.Positive(len(pending.unkeyed)) ||
		count.Positive(cfg.CoverFloor()) {
		return testsFor(dir, cfg, by, out, ask)
	}
	store, err := fingerprint.OpenStore(dir, "")
	if err != nil {
		fmt.Fprintf(errs, "fingerprint: no store, so all run: %v\n", err)
		return testsFor(dir, cfg, by, out, ask)
	}
	defer store.Close()
	plan := sealedPlan(dir, withNested(ask.modules), pending, ask.fresh,
		errs)
	taken, err := fingerprint.Take(store, plan, goTester{dir: dir,
		cfg: cfg, by: by, out: out, run: ask, all: len(plan.Keys),
		module: plan.Module, found: plan.Modules}, errs)
	seal.taken = &taken
	pending.skipped = taken.Reused
	sayReused(errs, namerOf(dir, ask.modules), taken.Reused)
	if err == nil && count.None(len(taken.Ran)) {
		err = emptyProfile(dir)
	}
	return err
}

// sealedPlan is what Take is told: the modules nested ones name packages
// by, nil for one module, the keys the filing made before the tests,
// which are reusable, and who says which packages kept their key.
func sealedPlan(dir string, nested []modules.Module, pending *filing,
	fresh bool, errs io.Writer) fingerprint.Plan {
	plan := fingerprint.Plan{Module: config.Module(dir), Modules: nested,
		Keys: map[string]fingerprint.Keyed{}, Fresh: fresh}
	for pkg, key := range pending.keyed {
		plan.Keys[pkg] = fingerprint.Keyed{Sum: key.Sum,
			Reusable: !key.Unversioned()}
	}
	plan.Unmoved = func(pkgs []string) []string {
		var asked []reported
		for _, pkg := range pkgs {
			asked = append(asked, reported{pkg: pkg, passed: true})
		}
		var kept []string
		for _, one := range pending.unmoved(asked, errs) {
			kept = append(kept, one.pkg)
		}
		return kept
	}
	return plan
}

// sayReused says how many packages were not run, their entries being
// current, and their names, as name gives them, when there are few.
func sayReused(out io.Writer, name packageNamer, reused []string) {
	if count.None(len(reused)) {
		return
	}
	said := fmt.Sprintf("fingerprint: %d sealed and current, not run",
		len(reused))
	if len(reused) <= fewNamed {
		names := make([]string, count.Nothing, len(reused))
		for _, pkg := range reused {
			names = append(names, name(pkg))
		}
		slices.Sort(names)
		said += " (" + strings.Join(names, ", ") + ")"
	}
	fmt.Fprintln(out, said)
}

// emptyProfile writes a cover profile with no block, for a run that ran
// no package, so that what reads the profile after the tests finds one.
func emptyProfile(dir string) error {
	if err := makeProfileFolder(dir); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	err = root.WriteFile(goProfile, []byte("mode: set\n"), profileMode)
	return errors.Join(err, root.Close())
}

// goTester is go test, as fingerprint.Take asks it to run some packages:
// the way check --cover runs them, over those packages. when they are all
// the packages that have tests it is the ordinary run of ./..., so a
// check and this give go the same words.
//
// found is every module of a repository with nested ones, nil for one.
type goTester struct {
	dir, module string
	found       []modules.Module
	cfg         config.Config
	by          runner
	out         io.Writer
	run         testRun
	// all is how many packages have tests.
	all int
}

// Run runs the tests of the packages and says what go test said and the
// statements of each file the profile names.
func (tester goTester) Run(packages []string) (string, []fingerprint.Cover,
	error) {
	var said []string
	ask := tester.run
	ask.heard = func(each string) {
		said = append(said, each)
		tester.run.heard(each)
	}
	if len(packages) < tester.all {
		ask.listed = listedOnly(packages)
	}
	if err := testsFor(tester.dir, tester.cfg, tester.by, tester.out,
		ask); err != nil {
		return strings.Join(said, "\n"), nil, err
	}
	covers, err := coversOf(tester.dir, tester.module, tester.found)
	return strings.Join(said, "\n"), covers, err
}

// listedOnly is the lister of exactly these packages, the plain group and
// the rapid group as go list says them.
func listedOnly(wanted []string) lister {
	return func(dir string, rapid bool, by runner) ([]string, []string,
		error) {
		said, err := by(dir, "go", "list", "-f", testedFormat, "./...")
		if err != nil {
			return nil, nil, err
		}
		plain, withRapid := splitRapid(said)
		keep := func(pkgs []string) []string {
			return slices.DeleteFunc(pkgs, func(pkg string) bool {
				return !slices.Contains(wanted, pkg)
			})
		}
		plain, withRapid = keep(plain), keep(withRapid)
		if !rapid {
			plain, withRapid = slices.Concat(plain, withRapid), nil
		}
		return plain, withRapid, nil
	}
}

// coversOf is the statements of each file the merged profile names, by
// directory under the module, or from the repository root by the module
// that holds it when found has nested modules. a file outside the module,
// or in no module, is an error.
func coversOf(dir, module string, found []modules.Module) (
	[]fingerprint.Cover, error) {
	files, err := profileFiles(dir)
	if err != nil {
		return nil, err
	}
	var covers []fingerprint.Cover
	for _, file := range files {
		at, err := coveredDir(file.path, module, found)
		if err != nil {
			return nil, err
		}
		covers = append(covers, fingerprint.Cover{Dir: at,
			Statements: file.count, Covered: file.ran})
	}
	return covers, nil
}

// fingerprintOf is the fingerprint of the tree whose tests have run: its
// Go files, and what Take found, or with none the whole profile and what
// each go test said.
func fingerprintOf(here repo.Repo, seal *sealing) (fingerprint.Fingerprint,
	error) {
	who, sources, err := fingerprint.Walk(here)
	if err != nil {
		return fingerprint.Fingerprint{}, err
	}
	if seal.taken != nil {
		return fingerprint.Build(who, sources, seal.taken.Covers,
			seal.taken.Results), nil
	}
	module := config.Module(here.Dir())
	found, err := sealedModules(here.Dir())
	if err != nil {
		return fingerprint.Fingerprint{}, err
	}
	covers, err := coversOf(here.Dir(), module, found)
	if err != nil {
		return fingerprint.Fingerprint{}, err
	}
	results := heardResults(strings.Join(seal.heard, "\n"), module, found)
	return fingerprint.Build(who, sources, covers, results), nil
}

// carriedFile is a file a release carries in its tree: its path there
// and its body. the zero one is none.
type carriedFile struct {
	path string
	body string
}

// errFingerprintMoved is a fingerprint not taken of the commit released
// in a clean tree: the tree moved while it was taken.
var errFingerprintMoved = errors.New("the fingerprint is not of the " +
	"commit released; the tree changed while it was taken, try again")

// fromSource refuses a fingerprint that names a commit other than
// source, or a dirty tree, saying which.
func fromSource(made fingerprint.Fingerprint, source string) error {
	who := made.Body.Identity
	if who.Commit != source {
		return fmt.Errorf("%w: it names %s, the release is %s",
			errFingerprintMoved, who.Commit, source)
	}
	if who.Dirty {
		return fmt.Errorf("%w: the tree was dirty", errFingerprintMoved)
	}
	return nil
}

// took runs what a test asked to run once the fingerprint is taken.
func (seal *sealing) took() {
	if seal.taking != nil {
		seal.taking()
	}
}

// fileFingerprint takes the fingerprint of the release's tree from the
// tests its checks ran, as the file the release carries at its path
// under .game5/metrics, and says so on out. it writes nothing. one not
// of source, or taken while the tree moved, is refused.
func fileFingerprint(here repo.Repo, tag, source string, seal *sealing,
	out io.Writer) (carriedFile, error) {
	made, err := fingerprintOf(here, seal)
	if err == nil {
		err = fromSource(made, source)
	}
	if err == nil {
		seal.took()
		err = releaseStillAt(here, source)
	}
	if err != nil {
		return carriedFile{}, err
	}
	filed := carriedFile{path: fingerprint.Path(tag), body: made.Text()}
	_, err = fmt.Fprintf(out, "release: fingerprint %s in the release "+
		"at %s\n", made.Hash, filed.path)
	return filed, err
}
