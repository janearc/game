package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/reach"
)

// reachedCode is the package of the module reach is shown on: two
// functions and a variable.
const reachedCode = "package a\n\nvar V = 1\n\n" +
	"func F() int {\n\treturn 1\n}\n\n" +
	"func G() int {\n\treturn 2\n}\n"

// reachedModule is a module of one package with three tests: one
// reaching F, one G, and one both.
func reachedModule(t *testing.T) string {
	t.Helper()
	return tree(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.21\n",
		"a/a.go": reachedCode,
		"a/a_test.go": "package a\n\nimport \"testing\"\n\n" +
			"func TestF(t *testing.T) { F() }\n\n" +
			"func TestG(t *testing.T) { G() }\n\n" +
			"func TestBoth(t *testing.T) { F(); G() }\n",
	})
}

// realGo runs go and test binaries for real, with go's toolchain, work
// file and flags left alone.
func realGo(dir, name string, args ...string) (string, error) {
	words := append([]string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=",
		name}, args...)
	return run(dir, "env", words...)
}

// reachSaid is what reach says of dir, goBroke the test on an error.
func reachSaid(t *testing.T, dir string, by runner,
	words ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := reachAnswer(repoAt(dir), dotted(t), by, words,
		&out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// collect, change one function's body, and reach names the two tests
// that reached it; change a package variable, and reach names all three
// and says why. go runs for real.
func TestReachEndToEnd(t *testing.T) {
	t.Parallel()
	needGo(t)
	dir := reachedModule(t)
	var out bytes.Buffer
	err := collectReach(repoAt(dir), dotted(t), realGo, reachAsked{
		pkg: "a", workers: 2, clock: time.Now}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(),
		"collected a: 3 tests, 3 passed alone, 0 left out") {
		t.Fatalf("collect said\n%s", out.String())
	}
	change(t, dir, "a/a.go", strings.Replace(reachedCode, "return 1",
		"return 10", count.One))
	said := reachSaid(t, dir, realGo)
	for _, want := range []string{"2 of 3 tests reached",
		"changed: a/a.go:F", "-run '^(TestBoth|TestF)$'"} {
		if !strings.Contains(said, want) {
			t.Errorf("a body changed: no %q in\n%s", want, said)
		}
	}
	change(t, dir, "a/a.go", strings.Replace(reachedCode, "V = 1",
		"V = 2", count.One))
	said = reachSaid(t, dir, realGo)
	for _, want := range []string{"3 of 3 tests reached",
		"everything reached: a/a.go: outside its functions changed",
		"run the package whole"} {
		if !strings.Contains(said, want) {
			t.Errorf("a variable changed: no %q in\n%s", want, said)
		}
	}
}

// collected is testedTree with a's evidence filed through the fake go,
// which lists no test, and what collect said.
func collected(t *testing.T, cfg config.Config) (string, *goFake,
	string) {
	t.Helper()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	var out bytes.Buffer
	err := collectReach(repoAt(dir), cfg, fake.run, reachAsked{
		pkg: "./a/", workers: count.One, clock: time.Now}, &out)
	if err != nil {
		t.Fatal(err)
	}
	return dir, fake, out.String()
}

// the rapid count goes to the build as check gives it, and the cost
// said before is the last check's.
func TestCollectIsAskedAsCheckRuns(t *testing.T) {
	t.Parallel()
	cfg := dotted(t, "rapid checks 2")
	_, fake, said := collected(t, cfg)
	built := slices.ContainsFunc(fake.calls, func(call string) bool {
		return strings.HasPrefix(call, "env RAPID_CHECKS=2 go test -c") &&
			strings.Contains(call, "-ldflags=-X=game.rapidChecks=2")
	})
	if !built {
		t.Errorf("no build as check runs it in %q", fake.calls)
	}
	if !strings.Contains(said, "no cost of its tests is filed") ||
		!strings.Contains(said, "collected a: 0 tests") {
		t.Errorf("collect said\n%s", said)
	}
}

func TestAntiCollectWithoutRapidChecksSetsNothing(t *testing.T) {
	t.Parallel()
	_, fake, _ := collected(t, dotted(t))
	if slices.ContainsFunc(fake.calls, func(call string) bool {
		return strings.Contains(call, "RAPID_CHECKS")
	}) {
		t.Errorf("a count was set with none asked: %q", fake.calls)
	}
}

// with a check filed, collect says what it cost.
func TestCollectSaysTheLastCost(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := dotted(t)
	put(t, dir, cfg, fake, "a", evidence.Record{Passed: true,
		Seconds: 0.5})
	store, err := evidence.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if got := lastCost(store, testedModule+"/a"); !strings.Contains(got,
		"last took 0.5 s") {
		t.Errorf("last cost %q", got)
	}
}

// goBroke is a runner that fails every call.
func goBroke(string, string, ...string) (string, error) {
	return "", errors.New("go broke")
}

// what collect cannot do is the error: no go.mod, go goBroke, a package
// it does not know, a build that fails, a store it cannot open.
func TestCollectRefusals(t *testing.T) {
	t.Parallel()
	asked := reachAsked{pkg: "a", workers: count.One, clock: time.Now}
	collectOf := func(dir string, by runner, pkg string) error {
		asked := asked
		asked.pkg = pkg
		return collectReach(repoAt(dir), dotted(t), by, asked,
			&bytes.Buffer{})
	}
	if err := collectOf(t.TempDir(), goBroke, "a"); err == nil ||
		!strings.Contains(err.Error(), "no go.mod") {
		t.Errorf("no go.mod: %v", err)
	}
	dir := testedTree(t)
	if err := collectOf(dir, goBroke, "a"); err == nil {
		t.Error("go goBroke was collected")
	}
	fake := testedFake(t, dir)
	if err := collectOf(dir, fake.run, "z"); err == nil ||
		!strings.Contains(err.Error(), "z is not a package") {
		t.Errorf("a package not known: %v", err)
	}
	breaking := func(at, name string, args ...string) (string, error) {
		if slices.Contains(args, "-c") {
			return "", errors.New("build broke")
		}
		return fake.run(at, name, args...)
	}
	if err := collectOf(dir, breaking, "a"); err == nil ||
		!strings.Contains(err.Error(), "build broke") {
		t.Errorf("a broken build: %v", err)
	}
	closed := testedTree(t)
	closedFake := testedFake(t, closed)
	barred(t, closed)
	if err := collectOf(closed, closedFake.run, "a"); err == nil {
		t.Error("a repository that cannot be opened was collected")
	}
}

// barred makes a directory one that can be passed through and not read,
// until the test ends.
func barred(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

// the verb's words: --workers a number of one or more, and one
// package.
func TestCollectVerbWords(t *testing.T) {
	t.Parallel()
	for _, words := range [][]string{
		{"reach", "--collect", "--workers", "none", "a"},
		{"reach", "--collect", "--workers", "0", "a"},
		{"reach", "--collect"},
		{"reach", "--collect", "a", "b"},
	} {
		var out, errs bytes.Buffer
		code := runPzm(words, t.TempDir(), t.TempDir(), t.TempDir(),
			strings.NewReader(""), &out, &errs)
		if code == exitOK || !strings.Contains(errs.String(), "reach:") {
			t.Errorf("%q: %d, %s", words, code, errs.String())
		}
	}
	var out, errs bytes.Buffer
	code := runPzm([]string{"reach", "--collect", "--workers", "3", "a"},
		t.TempDir(), t.TempDir(), t.TempDir(), strings.NewReader(""),
		&out, &errs)
	if code == exitOK || !strings.Contains(errs.String(), "no go.mod") {
		t.Errorf("good words: %d, %s", code, errs.String())
	}
}

// reach through the command in a tree with no go.mod says so.
func TestReachVerbWithoutGoMod(t *testing.T) {
	t.Parallel()
	var out, errs bytes.Buffer
	code := runPzm([]string{"reach"}, t.TempDir(), t.TempDir(),
		t.TempDir(), strings.NewReader(""), &out, &errs)
	if code != exitOK || !strings.Contains(out.String(), "no go.mod") {
		t.Errorf("%d: %s %s", code, out.String(), errs.String())
	}
}

// a package is named by its folder or its import path.
func TestImportPath(t *testing.T) {
	t.Parallel()
	for word, want := range map[string]string{
		".": "example.com/m", "": "example.com/m",
		"example.com/m": "example.com/m", "./a/": "example.com/m/a",
		"a": "example.com/m/a", "example.com/m/a": "example.com/m/a",
	} {
		if got := importPath("example.com/m", word); got != want {
			t.Errorf("%q: %q, want %q", word, got, want)
		}
	}
}

// with nothing named, the stale packages with evidence are answered,
// and the others counted; a current package is not stale.
func TestReachAnswersTheStaleWithEvidence(t *testing.T) {
	t.Parallel()
	cfg := dotted(t)
	dir, fake, _ := collected(t, cfg)
	put(t, dir, cfg, fake, "b", evidence.Record{Passed: true})
	said := reachSaid(t, dir, fake.run)
	for _, want := range []string{"a  evidence of ",
		"0 of 0 tests reached", "nothing to run",
		"reach: 1 stale with no evidence"} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q in\n%s", want, said)
		}
	}
	if strings.Contains(said, "\nb ") {
		t.Errorf("a current package was answered:\n%s", said)
	}
}

func TestAntiNoEvidenceAnswersNone(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	said := reachSaid(t, dir, fake.run)
	if !strings.Contains(said, "no stale package has evidence") ||
		!strings.Contains(said, "3 stale with no evidence") {
		t.Errorf("said\n%s", said)
	}
}

// a package named that has no evidence says how to collect it.
func TestReachOfAPackageWithoutEvidence(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	said := reachSaid(t, dir, fake.run, "c")
	if !strings.Contains(said, "c  no evidence, so everything reached; "+
		"collect it with game reach --collect c") {
		t.Errorf("said\n%s", said)
	}
}

// what reach cannot answer is the error: go goBroke, a package it does
// not know, a store it cannot open or read, evidence that does not read
// and source that does not parse.
func TestReachRefusals(t *testing.T) {
	t.Parallel()
	answer := func(dir string, by runner, words ...string) error {
		return reachAnswer(repoAt(dir), dotted(t), by, words,
			&bytes.Buffer{})
	}
	dir, fake, _ := collected(t, dotted(t))
	if err := answer(dir, goBroke); err == nil {
		t.Error("go goBroke was answered")
	}
	if err := answer(dir, fake.run, "z"); err == nil {
		t.Error("a package not known was answered")
	}
	change(t, dir, "a/a.go", "package a\nfunc {")
	if err := answer(dir, fake.run, "a"); err == nil {
		t.Error("source that does not parse was answered")
	}
	coverage := filepath.Join(dir, ".game5", "testing", "coverage",
		testedModule, "a")
	sums, _ := os.ReadDir(coverage)
	change(t, dir, filepath.Join(".game5", "testing", "coverage",
		testedModule, "a", sums[count.First].Name()), "{")
	if err := answer(dir, fake.run, "a"); err == nil {
		t.Error("evidence that does not read was answered")
	}
	closed := testedTree(t)
	closedFake := testedFake(t, closed)
	barred(t, closed)
	if err := answer(closed, closedFake.run); err == nil {
		t.Error("a store that cannot be opened was answered")
	}
}

// a record that cannot be read at all, or a package's coverage folder
// that is a file, stops the choosing.
func TestChoosingStopsOnAStoreItCannotRead(t *testing.T) {
	t.Parallel()
	answer := func(dir string, by runner) error {
		return reachAnswer(repoAt(dir), dotted(t), by, nil,
			&bytes.Buffer{})
	}
	cfg := dotted(t)
	dir := testedTree(t)
	fake := testedFake(t, dir)
	key := keyOf(t, dir, cfg, fake, false, "a")
	put(t, dir, cfg, fake, "a", evidence.Record{Passed: true})
	record := filepath.Join(dir, ".game5", "testing", "results",
		testedModule, "a", key.Sum+".json")
	if err := os.Chmod(record, 0o000); err != nil {
		t.Fatal(err)
	}
	if err := answer(dir, fake.run); err == nil {
		t.Error("a record that cannot be read was passed over")
	}
	other := testedTree(t)
	otherFake := testedFake(t, other)
	folder := filepath.Join(other, ".game5", "testing", "coverage",
		testedModule)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	change(t, folder, "a", "not a folder")
	if err := answer(other, otherFake.run); err == nil {
		t.Error("a coverage folder that is a file was passed over")
	}
}

// what an answer says: why everything, the new tests' cost, what
// changed, the left out, and how to run.
func TestSayReach(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	cov := reach.Coverage{When: time.Date(2026, 11, 13, 14, 2, 0, 0,
		time.UTC), Left: []string{"ExampleX"}}
	sayReach(&out, "a", cov, reach.Changes{
		Functions: []string{"a.go:A", "a.go:B", "a.go:C"},
		New:       []string{"a.go:D", "a.go:E", "a.go:F"},
	}, reach.Answer{Why: []string{"a.go:D is new"},
		Reached: []string{"TestA", "TestB"},
		Tests:   []string{"TestA", "TestB"}, Seconds: 2, Of: 3,
		Unknown: count.One})
	want := "a  evidence of 2026-11-13 14:02 UTC, advice\n" +
		"  everything reached: a.go:D is new\n" +
		"  2 of 2 tests reached, 2.0 s of 3.0 s, and 1 new not known\n" +
		"  changed: a.go:A, a.go:B, a.go:C, a.go:D, a.go:E, and 1 more\n" +
		"  run the package whole\n" +
		"  1 benchmarks, fuzz targets and examples were not measured\n"
	if out.String() != want {
		t.Errorf("said\n%s\nwant\n%s", out.String(), want)
	}
}

// a pattern past its length is not printed; some tests reached are
// given by one.
func TestRunSaid(t *testing.T) {
	t.Parallel()
	some := reach.Answer{Reached: []string{"TestA"},
		Tests: []string{"TestA", "TestB"}}
	if got := runSaid(some); got != "-run '^(TestA)$'" {
		t.Errorf("some: %q", got)
	}
	long := reach.Answer{Tests: []string{"TestLast"}}
	for len(reach.Pattern(long.Reached)) < longPattern {
		long.Reached = append(long.Reached, "TestAVeryLongNameIndeed")
		long.Tests = append(long.Tests, "TestAVeryLongNameIndeed")
	}
	if got := runSaid(long); !strings.Contains(got, "too long to print") {
		t.Errorf("long: %q", got)
	}
}

// the examples and fuzz targets that were not measured are said as
// reached with the tests, their cost not known, and are in the pattern.
func TestSayReachSaysTheExamplesReachedToo(t *testing.T) {
	t.Parallel()
	answer := reach.Answer{Reached: []string{"TestA"},
		Tests:      []string{"TestA", "TestB"},
		Unmeasured: []string{"ExampleA", "FuzzB"}, Seconds: 1, Of: 2}
	var out bytes.Buffer
	sayReach(&out, "a", reach.Coverage{}, reach.Changes{}, answer)
	for _, want := range []string{"1 of 2 tests reached, 1.0 s of 2.0 s\n" +
		"  and 2 examples and fuzz targets that were not measured, " +
		"cost not known\n", "-run '^(TestA|ExampleA|FuzzB)$'\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("said\n%s\nwant %q", out.String(), want)
		}
	}
}

// the anti-test: with none unmeasured, the line does not say so.
func TestAntiSayReachWithNoExamplesSaysNone(t *testing.T) {
	t.Parallel()
	answer := reach.Answer{Reached: []string{"TestA"},
		Tests: []string{"TestA", "TestB"}, Seconds: 1, Of: 2}
	var out bytes.Buffer
	sayReach(&out, "a", reach.Coverage{}, reach.Changes{}, answer)
	if strings.Contains(out.String(), "examples and fuzz targets that") ||
		!strings.Contains(out.String(), "-run '^(TestA)$'\n") {
		t.Errorf("said\n%s", out.String())
	}
}

// a pattern too long only with the examples is not printed, and says
// how many it names.
func TestRunSaidCountsTheExamplesInALongPattern(t *testing.T) {
	t.Parallel()
	answer := reach.Answer{Reached: []string{"TestA"},
		Tests: []string{"TestA", "TestB"}}
	for len(reach.Pattern(answer.Run())) < longPattern {
		answer.Unmeasured = append(answer.Unmeasured,
			"ExampleAVeryLongNameIndeed")
	}
	got := runSaid(answer)
	want := fmt.Sprintf("the -run pattern for %d names is %d "+
		"characters, too long to print", len(answer.Run()),
		len(reach.Pattern(answer.Run())))
	if got != want {
		t.Errorf("long: %q, want %q", got, want)
	}
}

// filedCoverage is how many coverage records of package a are filed in
// dir.
func filedCoverage(t *testing.T, dir string) int {
	t.Helper()
	store, err := evidence.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sums, err := store.Kept("coverage", testedModule+"/a")
	if err != nil {
		t.Fatal(err)
	}
	return len(sums)
}

// a package edited while it is collected files nothing, and says so.
func TestCollectFilesNothingForAPackageChangedWhileCollected(
	t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	editing := func(at, name string, args ...string) (string, error) {
		if slices.Contains(args, "-c") {
			change(t, dir, "a/a.go", "package a\n\nvar Edited = 1\n")
		}
		return fake.run(at, name, args...)
	}
	var out bytes.Buffer
	err := collectReach(repoAt(dir), dotted(t), editing, reachAsked{
		pkg: "a", workers: count.One, clock: time.Now}, &out)
	if err != nil {
		t.Fatal(err)
	}
	want := "reach: not filed: " + testedModule + "/a changed while " +
		"it was collected\n"
	if !strings.HasSuffix(out.String(), want) ||
		strings.Contains(out.String(), "reach: collected") ||
		filedCoverage(t, dir) != count.Nothing {
		t.Errorf("collect said\n%s\nfiled %d", out.String(),
			filedCoverage(t, dir))
	}
}

// the anti-test: left alone, the collection files and says it did.
func TestAntiCollectOfAPackageLeftAloneIsFiled(t *testing.T) {
	t.Parallel()
	dir, _, said := collected(t, dotted(t))
	if strings.Contains(said, "not filed") ||
		!strings.Contains(said, "reach: collected a:") ||
		filedCoverage(t, dir) != count.One {
		t.Errorf("collect said\n%s\nfiled %d", said,
			filedCoverage(t, dir))
	}
}

// keys that cannot be made again, a package gone from them, or one
// that kept its key: only the last is kept.
func TestKeptKey(t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "m/a", Sum: "one"}
	broke := func() ([]keys.Key, error) {
		return nil, errors.New("go broke")
	}
	gone := func() ([]keys.Key, error) {
		return []keys.Key{{Package: "m/b", Sum: "one"}}, nil
	}
	moved := func() ([]keys.Key, error) {
		return []keys.Key{{Package: "m/a", Sum: "two"}}, nil
	}
	same := func() ([]keys.Key, error) {
		return []keys.Key{{Package: "m/a", Sum: "one"}}, nil
	}
	for name, again := range map[string]func() ([]keys.Key, error){
		"broke": broke, "gone": gone, "moved": moved, "nil": nil} {
		var out bytes.Buffer
		if keptKey(&out, key, again) || !strings.HasPrefix(out.String(),
			"reach: not filed: ") {
			t.Errorf("%s: kept, or said %q", name, out.String())
		}
	}
	var out bytes.Buffer
	if !keptKey(&out, key, same) || out.Len() != count.Nothing {
		t.Errorf("same: not kept, or said %q", out.String())
	}
	out.Reset()
	keptKey(&out, key, broke)
	if !strings.Contains(out.String(), "keys after the collection: go "+
		"broke") {
		t.Errorf("broke said %q", out.String())
	}
}
