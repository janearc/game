package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
)

// staleCfg is the config of the stale tests: two checks of rapid, as
// the tree has a package a that imports it.
func staleCfg(t *testing.T, more ...string) config.Config {
	t.Helper()
	return dotted(t, append([]string{"rapid checks 2"}, more...)...)
}

// filedAll files every package of testedTree as it is, passed, but for
// the packages named in failed.
func filedAll(t *testing.T, dir string, cfg config.Config, fake *goFake,
	failed ...string) {
	t.Helper()
	for _, name := range testedNames {
		put(t, dir, cfg, fake, name, evidence.Record{
			Passed: !slices.Contains(failed, name), Seconds: unknown,
			Coverage: unknown})
	}
}

// staleCheck is check --stale on dir: what it said and its error.
func staleCheck(t *testing.T, dir string, cfg config.Config, fake *goFake,
	args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := argsCheckBy(t, dir, cfg, append([]string{"--stale"}, args...),
		fake.run, &out)
	return out.String(), err
}

// testedRuns is the go test calls of the fake, as words.
func testedRuns(fake *goFake) []string {
	var runs []string
	for _, call := range fake.calls {
		if strings.Contains(call, "go test ") {
			runs = append(runs, call)
		}
	}
	return runs
}

// --stale is a switch of check, and only --stale sets it.
func TestStaleIsReadFromTheFlag(t *testing.T) {
	t.Parallel()
	if got := coverWanted(mustCall(t, "check", []string{"--stale"})); got !=
		(coverAsk{stale: true}) {
		t.Errorf("--stale: %+v", got)
	}
	if got := coverWanted(mustCall(t, "check", nil)); got.stale {
		t.Errorf("no flag: %+v", got)
	}
}

// everything current and passed: no go test runs, and it says why, with
// the names.
func TestStaleRunsNothingWhenAllIsCurrent(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	out, err := staleCheck(t, dir, cfg, fake)
	want := "check: 3 current, not run: go would give them from its " +
		"cache (a, b, c)\n" + nothingRun
	if err != nil || out != want || testedRuns(fake) != nil {
		t.Errorf("%v, said %q, runs %q", err, out, testedRuns(fake))
	}
}

// anti-test: the same without the flag runs both groups, says nothing of
// what it skipped, and prints what it printed before.
func TestAntiCheckWithoutStaleRunsEverything(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	var out bytes.Buffer
	err := argsCheckBy(t, dir, cfg, nil, fake.run, &out)
	if err != nil || testRuns(fake.calls) != bothGroups ||
		strings.Contains(out.String(), "not run") {
		t.Errorf("%v, runs %q, said %q", err, testedRuns(fake), out.String())
	}
	for _, call := range testedRuns(fake) {
		if !strings.Contains(call, "example.com/m/c") &&
			!strings.Contains(call, "example.com/m/a") {
			t.Errorf("a group not given its packages: %s", call)
		}
	}
	if strings.Contains(strings.Join(fake.calls, "\n"), "{{if or") {
		t.Errorf("the ordinary run asked for tested packages: %q",
			fake.calls)
	}
}

// one stale package runs, alone, in its own group; the rest are said.
func TestStaleRunsOnlyTheStalePackage(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
	out, err := staleCheck(t, dir, cfg, fake)
	runs := testedRuns(fake)
	if err != nil || len(runs) != count.One ||
		!strings.HasSuffix(runs[count.First], " example.com/m/c") ||
		strings.Contains(runs[count.First], "example.com/m/a") ||
		strings.Contains(runs[count.First], "RAPID_CHECKS") ||
		out != "check: 2 current, not run: go would give them from its "+
			"cache (a, b)\n" {
		t.Errorf("%v, said %q, runs %q", err, out, runs)
	}
}

// anti-test: a changed b is linked by a, so a runs too, in the rapid
// group, and b in the plain one: two runs, c skipped.
func TestAntiStaleRunsWhatLinksTheChange(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	change(t, dir, "b/b.go", "package b\n\nvar B = 1\n")
	out, err := staleCheck(t, dir, cfg, fake)
	runs := testedRuns(fake)
	if err != nil || len(runs) != bothGroups ||
		!strings.Contains(runs[count.First], "RAPID_CHECKS=2 go test") ||
		!strings.HasSuffix(runs[count.First], " example.com/m/a") ||
		!strings.HasSuffix(runs[count.One], " example.com/m/b") ||
		!strings.Contains(out, "1 current, not run") {
		t.Errorf("%v, said %q, runs %q", err, out, runs)
	}
}

// a package that is current but whose last result was a failure is run.
func TestStaleRunsACurrentFailure(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake, "b")
	out, err := staleCheck(t, dir, cfg, fake)
	runs := testedRuns(fake)
	if err != nil || len(runs) != count.One ||
		!strings.HasSuffix(runs[count.First], " example.com/m/b") ||
		!strings.Contains(out, "2 current, not run") {
		t.Errorf("%v, said %q, runs %q", err, out, runs)
	}
}

// a floor runs every package, and says why; --cover too.
func TestStaleWithAFloorOrCoverRunsAll(t *testing.T) {
	t.Parallel()
	for _, each := range []struct {
		cfg  []string
		args []string
		why  string
	}{
		{[]string{"cover 10"}, nil, "check: a cover floor is set, " +
			"which is judged on every package; running all\n"},
		{nil, []string{"--cover"}, "check: --cover reports on every " +
			"package; running all\n"},
	} {
		dir := testedTree(t)
		fake := testedFake(t, dir)
		fake.profiles = map[string]string{
			"example.com/m/a": "mode: set\nexample.com/m/a/a.go:1.1,2.2 1 1\n",
			"example.com/m/b": "mode: set\nexample.com/m/b/b.go:1.1,2.2 1 1\n"}
		cfg := staleCfg(t, each.cfg...)
		filedAll(t, dir, cfg, fake)
		out, err := staleCheck(t, dir, cfg, fake, each.args...)
		if err != nil || testRuns(fake.calls) != bothGroups ||
			!strings.HasPrefix(out, each.why) ||
			strings.Contains(out, "not run") {
			t.Errorf("%v: %v, said %q, runs %q", each, err, out,
				testedRuns(fake))
		}
	}
}

// anti-test: with no floor and no report the same records skip all.
func TestAntiStaleWithNoFloorSkips(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	out, err := staleCheck(t, dir, cfg, fake)
	if err != nil || strings.Contains(out, "running all") ||
		testRuns(fake.calls) != count.Nothing {
		t.Errorf("%v, said %q", err, out)
	}
}

// a fresh check ignores --stale: both groups run with -count=1 and
// nothing is said of skipping, though every package is current.
func TestFreshCheckIgnoresStale(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	var out bytes.Buffer
	err := checkWith(repoAt(dir), cfg, fake.run, &out,
		coverAsk{fresh: true, stale: true})
	if err != nil || testRuns(fake.calls) != bothGroups ||
		strings.Contains(out.String(), "not run") {
		t.Fatalf("%v, said %q, runs %q", err, out.String(),
			testedRuns(fake))
	}
	for _, call := range testedRuns(fake) {
		if !strings.Contains(call, "-count=1") {
			t.Errorf("not fresh: %s", call)
		}
	}
}

// packages whose keys could not be made are not skipped, whatever is
// filed: every package with tests runs.
func TestStaleRunsWhatItCannotKey(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	fake.packages = ""
	out, err := staleCheck(t, dir, cfg, fake)
	if err != nil || testRuns(fake.calls) != bothGroups ||
		strings.Contains(out, "not run") {
		t.Errorf("%v, said %q, runs %q", err, out, testedRuns(fake))
	}
}

// go list naming no package with tests is the ordinary run, not a
// skipped one.
func TestStaleWithNoListedTestsIsTheOrdinaryRun(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.listing = ""
	cfg := blankConfig()
	_, err := staleCheck(t, dir, cfg, fake)
	runs := testedRuns(fake)
	if err != nil || len(runs) != count.One ||
		!strings.HasSuffix(runs[count.First], " ./...") {
		t.Errorf("%v, runs %q", err, runs)
	}
}

// with no rapid checks the packages all run in one plain group, those
// that import rapid too, and many skipped are counted, not named.
func TestStaleWithoutRapidRunsOnePlainGroupAndCounts(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := blankConfig()
	filedAll(t, dir, cfg, fake)
	change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
	out, err := staleCheck(t, dir, cfg, fake)
	runs := testedRuns(fake)
	if err != nil || len(runs) != count.One ||
		!strings.HasSuffix(runs[count.First], " example.com/m/c") ||
		out != "check: 2 current, not run: go would give them from its "+
			"cache (a, b)\n" {
		t.Fatalf("%v, said %q, runs %q", err, out, runs)
	}
	var said bytes.Buffer
	saySkipped(&said, testedModule, []string{"m/a", "m/b", "m/c", "m/d",
		"m/e", "m/f"})
	if said.String() != "check: 6 current, not run: go would give them "+
		"from its cache\n" {
		t.Errorf("six: %q", said.String())
	}
}

// a go list that fails is the check's error.
func TestStaleListFailureIsTheError(t *testing.T) {
	t.Parallel()
	pending := &filing{dir: t.TempDir()}
	list := pending.onlyStale("m", &bytes.Buffer{}, &bytes.Buffer{})
	boom := errors.New("boom")
	_, _, err := list(pending.dir, false,
		func(string, string, ...string) (string, error) {
			return "", boom
		})
	if !errors.Is(err, boom) {
		t.Errorf("go list failing: %v", err)
	}
}

// a store that cannot be opened passes nothing, and says so.
func TestPassingWithNoStoreSaysAndPassesNothing(t *testing.T) {
	t.Parallel()
	gone := filepath.Join(t.TempDir(), "gone")
	var errs bytes.Buffer
	pending := &filing{dir: gone, keyed: map[string]keys.Key{
		"p": {Package: "p", Sum: "0"}}}
	got := pending.passing(&errs)
	if len(got) != count.Nothing ||
		!strings.Contains(errs.String(), "check: --stale: ") ||
		!strings.Contains(errs.String(), "running all") {
		t.Errorf("passed %v, said %q", got, errs.String())
	}
}

// anti-test: a record that is damaged is not a pass, is said, and the
// same package with its record whole is.
func TestPassingReadsPastADamagedRecord(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	key := keyOf(t, dir, cfg, fake, false, "a")
	pending := &filing{dir: dir,
		keyed: map[string]keys.Key{key.Package: key}}
	if got := pending.passing(&bytes.Buffer{}); !got[key.Package] {
		t.Fatalf("a whole record: %v", got)
	}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry,
		err error) error {
		if err == nil && !entry.IsDir() &&
			strings.Contains(path, key.Sum) {
			return os.WriteFile(path, []byte("junk\n"), 0o600)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	if got := pending.passing(&errs); got[key.Package] ||
		!strings.Contains(errs.String(), "check: --stale: ") {
		t.Errorf("a damaged record: %v, said %q", got, errs.String())
	}
}

// go run for real, in a module and a cache of its own under t.TempDir():
// check, then check --stale runs nothing, then after a file of one
// package changes, check --stale runs that package alone, and go does
// not say cached for it.
func TestStaleWithGoRunsOnlyTheChangedPackage(t *testing.T) {
	needGo(t)
	files := map[string]string{"go.mod": "module probe.test/m\n\ngo 1.21\n"}
	for _, name := range []string{"p", "q"} {
		files[name+"/"+name+".go"] = "package " + name + "\n"
		files[name+"/"+name+"_test.go"] = "package " + name +
			"\n\nimport \"testing\"\n\nfunc TestIt(t *testing.T) {}\n"
	}
	dir := tree(t, files)
	t.Setenv("GOCACHE", t.TempDir())
	t.Setenv("GOPATH", t.TempDir())
	t.Setenv("GOWORK", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOFLAGS", "")
	cfg := blankConfig()
	var first, second, third bytes.Buffer
	if err := argsCheckBy(t, dir, cfg, nil, run, &first); err != nil {
		t.Fatalf("check: %v\n%s", err, first.String())
	}
	if err := argsCheckBy(t, dir, cfg, []string{"--stale"}, run,
		&second); err != nil || !strings.Contains(second.String(),
		nothingRun) || strings.Contains(second.String(), "\nok ") {
		t.Fatalf("nothing changed: %v\n%s", err, second.String())
	}
	change(t, dir, "p/p.go", "package p\n\nvar P = 1\n")
	err := argsCheckBy(t, dir, cfg, []string{"--stale"}, run, &third)
	said := third.String()
	if err != nil || strings.Count(said, "ok ") != count.One ||
		!strings.Contains(said, "probe.test/m/p") ||
		strings.Contains(said, "probe.test/m/q\t") || cached(said) ||
		!strings.Contains(said, "1 current, not run") {
		t.Errorf("p changed: %v\n%s", err, said)
	}
}
