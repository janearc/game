package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/reach"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// reachWorkers is how many tests a collection runs at once unless told.
const reachWorkers = 4 // defined here: a few, beside other work

// reachTimeout is how long one test of a collection may run.
const reachTimeout = 10 * time.Minute

// longPattern is the length from which a -run pattern is not printed.
const longPattern = 1000 // defined here: past it, no one reads it

// mostSaid is how many reasons, or changed functions, a package's
// answer names before it says how many more.
const mostSaid = 5 // defined here: enough to say where to look

// collectHow is how a collection is asked for, on the command line.
const collectHow = "game reach --collect "

// byRunner is a runner as reach takes one.
type byRunner runner

// Run runs a program as the runner does.
func (by byRunner) Run(dir, name string, args ...string) (string,
	error) {
	return by(dir, name, args...)
}

// reachAsked is what a collection was asked for.
type reachAsked struct {
	pkg     string
	workers int
	clock   func() time.Time
}

// reachVerb is game reach: with --collect, the evidence of one package,
// collected in the tests lane; without, which tests a change reaches,
// running none.
func reachVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	if call.On("collect") {
		return inTestsLane(collectVerb)(here, cfg, call)
	}
	return reachAnswer(here, cfg, nil, call.Args(), call.Out())
}

// collectVerb is game reach --collect, of one package, with --workers.
func collectVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	asked := reachAsked{workers: reachWorkers, clock: time.Now}
	if call.Given("workers") {
		workers, err := strconv.Atoi(call.Value("workers"))
		if err != nil || !count.Positive(workers) {
			return fmt.Errorf("reach: --workers wants a number of "+
				"one or more, not %q", call.Value("workers"))
		}
		asked.workers = workers
	}
	if len(call.Args()) != count.One {
		return errors.New("reach: --collect takes one package, as " +
			collectHow + "cmd/game")
	}
	asked.pkg = call.Args()[count.First]
	return collectReach(here, cfg, nil, asked, call.Out())
}

// collectReach collects one package's evidence and files it: what each
// test reached, run alone, and what the source was. it says the cost
// before it starts and after it ends.
func collectReach(here repo.Repo, cfg config.Config, by runner,
	asked reachAsked, out io.Writer) error {
	if !hasModules(here) {
		return errors.New("reach: no go.mod, so no go tests to collect")
	}
	scope, err := reachScopeOf(here.Dir())
	if err != nil {
		return err
	}
	measured := count.Positive(cfg.CoverFloor())
	made, err := scope.keys(cfg, by, measured)
	if err != nil {
		return err
	}
	key, err := scope.keyed(made, asked.pkg)
	if err != nil {
		return err
	}
	store, err := evidence.Open(here.Dir())
	if err != nil {
		return err
	}
	defer store.Close()
	name := scope.name(key.Package)
	fmt.Fprintf(out, "reach: collecting %s: one build, then each test "+
		"alone, %d at once; %s\n", name, asked.workers,
		lastCost(store, key.Package))
	module, rel := scope.moduleOf(key.Package)
	plan := reach.Plan{Root: store.Root(), Dir: here.Dir(), Module: module,
		Rel: rel, Key: key, Workers: asked.workers, Timeout: reachTimeout,
		Clock: asked.clock}
	if rapidOf(key) != "" && count.Positive(cfg.RapidChecks()) {
		checks := cfg.RapidChecks()
		plan.Env = []string{fmt.Sprintf("%s=%d", rapidVariable, checks)}
		plan.Flags = []string{fmt.Sprintf("-ldflags=-X=%s=%d", unlinked,
			checks)}
	}
	cov, src, err := reach.Collect(byRunner(by.command()), plan)
	if err != nil {
		return err
	}
	if !keptKey(out, key, func() ([]keys.Key, error) {
		return scope.keys(cfg, by, measured)
	}) {
		return nil
	}
	if err := reach.File(store, cov, src); err != nil {
		return err
	}
	fmt.Fprintln(out, collectedSaid(name, cov))
	return nil
}

// keptKey is whether the package still has the key it was collected
// at, made again by again after the collection. when it does not, or
// the keys cannot be made again, that is said on out and nothing is
// to be filed: the coverage is of bytes that are not the ones hashed.
func keptKey(out io.Writer, key keys.Key,
	again func() ([]keys.Key, error)) bool {
	keyed := map[string]keys.Key{key.Package: key}
	kept, _, err := stillKeyed(keyed, again, []string{key.Package})
	switch {
	case err != nil:
		fmt.Fprintf(out, "reach: not filed: keys after the "+
			"collection: %v\n", err)
	case !kept[key.Package]:
		fmt.Fprintf(out, "reach: not filed: %s changed while it was "+
			"collected\n", key.Package)
	}
	return err == nil && kept[key.Package]
}

// lastCost is what the package's last filed check cost, as said before
// a collection.
func lastCost(store *evidence.Store, pkg string) string {
	rec, filed, _ := store.Latest(pkg)
	if !filed || rec.Seconds < count.Nothing {
		return "no cost of its tests is filed"
	}
	return "its tests last took " + seconds(rec.Seconds) +
		" together, and alone take more"
}

// collectedSaid is the line a collection ends with: what ran, what
// passed, what was left out, and what it cost.
func collectedSaid(name string, cov reach.Coverage) string {
	var passed int
	var spent float64
	for _, test := range cov.Tests {
		if test.Passed {
			passed++
		}
		spent += test.Seconds
	}
	return fmt.Sprintf("reach: collected %s: %d tests, %d passed alone, "+
		"%d left out; %s wall, %s of tests", name, len(cov.Tests),
		passed, len(cov.Left), seconds(cov.Seconds), seconds(spent))
}

// keyNamed is the key of the package a word names: its import path, or
// its folder under the module.
func keyNamed(made []keys.Key, module, word string) (keys.Key, error) {
	pkg := importPath(module, word)
	at := slices.IndexFunc(made, func(key keys.Key) bool {
		return key.Package == pkg
	})
	if at < count.Nothing {
		return keys.Key{}, fmt.Errorf("reach: %s is not a package of "+
			"module %s that has tests", word, module)
	}
	return made[at], nil
}

// importPath is the import path a word names: the module's own for "."
// or its path, a path under the module as it is, and a folder under it.
func importPath(module, word string) string {
	word = strings.TrimSuffix(strings.TrimPrefix(word, "./"), "/")
	switch {
	case word == "." || word == "" || word == module:
		return module
	case strings.HasPrefix(word, module+"/"):
		return word
	}
	return module + "/" + word
}

// reachAnswer says, for each package named, or else for each stale
// package that has evidence, which of its tests the change since the
// evidence reaches. it runs no test and writes nothing.
func reachAnswer(here repo.Repo, cfg config.Config, by runner,
	words []string, out io.Writer) error {
	if !hasModules(here) {
		fmt.Fprintln(out, "reach: no go.mod, so no go tests to say")
		return nil
	}
	scope, err := reachScopeOf(here.Dir())
	if err != nil {
		return err
	}
	made, err := scope.keys(cfg, by, count.Positive(cfg.CoverFloor()))
	if err != nil {
		return err
	}
	store, err := evidence.Open(here.Dir())
	if err != nil {
		return err
	}
	defer store.Close()
	chosen, lacking, err := chooseReach(store, made, scope, words)
	if err != nil {
		return err
	}
	for _, key := range chosen {
		if err := answerOne(out, scope, store, key); err != nil {
			return err
		}
	}
	if count.None(len(chosen)) {
		fmt.Fprintln(out, "reach: no stale package has evidence")
	}
	if count.Positive(lacking) {
		fmt.Fprintf(out, "reach: %d stale with no evidence; collect "+
			"with %sPACKAGE\n", lacking, collectHow)
	}
	return nil
}

// chooseReach is the keys of the packages named, or with none named,
// of the stale packages that have evidence, and how many stale have
// none.
func chooseReach(store *evidence.Store, made []keys.Key, scope reachScope,
	words []string) ([]keys.Key, int, error) {
	var chosen []keys.Key
	for _, word := range words {
		key, err := scope.keyed(made, word)
		if err != nil {
			return nil, count.Nothing, err
		}
		chosen = append(chosen, key)
	}
	if count.Positive(len(words)) {
		return chosen, count.Nothing, nil
	}
	var lacking int
	for _, key := range made {
		_, filed, err := store.Get(key.Package, key.Sum)
		if err != nil && !evidence.IsWarning(err) {
			return nil, count.Nothing, err
		}
		if filed {
			continue
		}
		sums, err := store.Kept("coverage", key.Package)
		if err != nil {
			return nil, count.Nothing, err
		}
		if count.None(len(sums)) {
			lacking++
			continue
		}
		chosen = append(chosen, key)
	}
	return chosen, lacking, nil
}

// answerOne says which of one package's tests the change since its
// newest evidence reaches.
func answerOne(out io.Writer, scope reachScope, store *evidence.Store,
	key keys.Key) error {
	name := scope.name(key.Package)
	cov, was, ok, err := reach.Newest(store, key.Package)
	if err != nil {
		return err
	}
	if !ok {
		fmt.Fprintf(out, "%s  no evidence, so everything reached; "+
			"collect it with %s%s\n", name, collectHow, name)
		return nil
	}
	hashes, err := reach.Snapshot(store.Root().FS(), key)
	if err != nil {
		return err
	}
	changes := reach.Diff(was, reach.Source{Key: key, Hashes: hashes})
	answer := reach.Reach(cov, changes, hashes.Tests)
	sayReach(out, name, cov, changes, answer)
	return nil
}

// sayReach says one package's answer: how old the evidence is, why
// everything is reached if it is, how many tests are reached and what
// they cost, what changed, and how to run them.
func sayReach(out io.Writer, name string, cov reach.Coverage,
	changes reach.Changes, answer reach.Answer) {
	fmt.Fprintf(out, "%s  evidence of %s, advice\n", name,
		cov.When.UTC().Format("2006-01-02 15:04 UTC"))
	if count.Positive(len(answer.Why)) {
		fmt.Fprintf(out, "  everything reached: %s\n",
			firstFew(answer.Why, "; "))
	}
	cost := seconds(answer.Seconds) + " of " + seconds(answer.Of)
	if count.Positive(answer.Unknown) {
		cost += fmt.Sprintf(", and %d new not known", answer.Unknown)
	}
	fmt.Fprintf(out, "  %d of %d tests reached, %s\n",
		len(answer.Reached), len(answer.Tests), cost)
	if count.Positive(len(answer.Unmeasured)) {
		fmt.Fprintf(out, "  and %d examples and fuzz targets that "+
			"were not measured, cost not known\n",
			len(answer.Unmeasured))
	}
	changed := slices.Concat(changes.Functions, changes.New)
	if count.Positive(len(changed)) {
		fmt.Fprintf(out, "  changed: %s\n", firstFew(changed, ", "))
	}
	fmt.Fprintf(out, "  %s\n", runSaid(answer))
	if count.Positive(len(cov.Left)) {
		fmt.Fprintf(out, "  %d benchmarks, fuzz targets and examples "+
			"were not measured\n", len(cov.Left))
	}
}

// runSaid is how to run the reached tests: nothing, the package whole,
// or a -run pattern when it is short enough to read.
func runSaid(answer reach.Answer) string {
	pattern := reach.Pattern(answer.Run())
	switch {
	case count.None(len(answer.Reached)):
		return "nothing to run"
	case len(answer.Reached) == len(answer.Tests):
		return "run the package whole"
	case len(pattern) >= longPattern:
		return fmt.Sprintf("the -run pattern for %d names is %d "+
			"characters, too long to print", len(answer.Run()),
			len(pattern))
	}
	return "-run '" + pattern + "'"
}

// firstFew is the first few words joined, then how many more.
func firstFew(words []string, join string) string {
	said := strings.Join(words[:min(len(words), mostSaid)], join)
	if more := len(words) - mostSaid; count.Positive(more) {
		said += fmt.Sprintf("%sand %d more", join, more)
	}
	return said
}
