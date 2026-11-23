package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
)

// sayingAllOk is what go test says of testedTree when every package
// passes.
var sayingAllOk = map[string]string{
	"example.com/m/a": "ok  \texample.com/m/a\t0.1s\n",
	"example.com/m/b": "ok  \texample.com/m/b\t0.1s\n",
	"example.com/m/c": "ok  \texample.com/m/c\t0.1s\n",
}

// checkedAll runs the tests of testedTree at dir as check does, with what
// the tests changed done by running, and says what check said on errs.
func checkedAll(t *testing.T, dir string, fake *goFake) string {
	t.Helper()
	fake.says = sayingAllOk
	var errs bytes.Buffer
	err := testedAndFiled(dir, staleCfg(t), fake.run, &bytes.Buffer{},
		&errs, coverAsk{}, false)
	if err != nil {
		t.Fatal(err)
	}
	return errs.String()
}

// a package changed while the tests ran is named and not filed, under
// the key it had or the key it has; the others are filed.
func TestCheckFilesNothingForAPackageChangedWhileItsTestsRan(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	before := keyOf(t, dir, cfg, fake, false, "c")
	fake.running = func(dir string, _ []string) {
		change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
	}
	errs := checkedAll(t, dir, fake)
	want := "check: not filed: example.com/m/c changed while its tests " +
		"ran\n"
	if errs != want {
		t.Errorf("said %q, want %q", errs, want)
	}
	for _, key := range []keys.Key{before,
		keyOf(t, dir, cfg, fake, false, "c")} {
		if _, ok := filed(t, dir, key); ok {
			t.Errorf("c was filed under %s", key.Sum)
		}
	}
	for _, name := range []string{"a", "b"} {
		if _, ok := filed(t, dir, keyOf(t, dir, cfg, fake, false,
			name)); !ok {
			t.Errorf("%s was not filed", name)
		}
	}
}

// anti-test: nothing changes while the tests run, and all are filed
// and nothing is said.
func TestAntiCheckFilesAllWhenNothingChanged(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.running = func(string, []string) {}
	if errs := checkedAll(t, dir, fake); errs != "" {
		t.Errorf("said %q", errs)
	}
	for _, name := range testedNames {
		if _, ok := filed(t, dir, keyOf(t, dir, staleCfg(t), fake, false,
			name)); !ok {
			t.Errorf("%s was not filed", name)
		}
	}
}

// a change to a package that others link moves their keys too, and none
// of them is filed.
func TestCheckFilesNothingForThePackagesLinkingAChangedOne(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.running = func(dir string, _ []string) {
		change(t, dir, "b/b.go", "package b\n\nvar B = 1\n")
	}
	errs := checkedAll(t, dir, fake)
	for _, name := range []string{"a", "b"} {
		if !strings.Contains(errs, "example.com/m/"+name+" changed") {
			t.Errorf("%s not named in %q", name, errs)
		}
	}
	if strings.Contains(errs, "example.com/m/c") {
		t.Errorf("c named in %q", errs)
	}
}

// keys that cannot be made after the tests file nothing, and that is
// said.
func TestCheckFilesNothingWhenItCannotKeyAfterTheTests(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.running = func(string, []string) { fake.packages = "{" }
	errs := checkedAll(t, dir, fake)
	if !strings.HasPrefix(errs, "check: not filed: keys after the "+
		"tests: ") {
		t.Errorf("said %q", errs)
	}
	fake.packages = testedListing(t, dir)
	for _, name := range testedNames {
		if _, ok := filed(t, dir, keyOf(t, dir, staleCfg(t), fake, false,
			name)); ok {
			t.Errorf("%s was filed", name)
		}
	}
}

// a package gone after the tests is not unmoved, and a package named
// twice is said once; one whose key is the same is kept.
func TestUnmovedLeavesOutThePackagesGoneOrChanged(t *testing.T) {
	t.Parallel()
	same := keys.Key{Package: "p", Sum: "1"}
	pending := &filing{keyed: map[string]keys.Key{"p": same,
		"q": {Package: "q", Sum: "1"}, "r": {Package: "r", Sum: "1"}},
		again: func() ([]keys.Key, error) {
			return []keys.Key{same, {Package: "q", Sum: "2"}}, nil
		}}
	found := []reported{{pkg: "p"}, {pkg: "q"}, {pkg: "q"}, {pkg: "r"}}
	var errs bytes.Buffer
	kept := pending.unmoved(found, &errs)
	if len(kept) != 1 || kept[0].pkg != "p" {
		t.Errorf("kept %+v", kept)
	}
	want := "check: not filed: q changed while its tests ran\n" +
		"check: not filed: r changed while its tests ran\n"
	if errs.String() != want {
		t.Errorf("said %q, want %q", errs.String(), want)
	}
}

// anti-test: with no way to key again nothing is kept, and it says so,
// as it does for a second keying that fails.
func TestAntiUnmovedKeepsNothingItCannotCheck(t *testing.T) {
	t.Parallel()
	found := []reported{{pkg: "p"}}
	var errs bytes.Buffer
	pending := &filing{keyed: map[string]keys.Key{"p": {Package: "p"}}}
	if kept := pending.unmoved(found, &errs); len(kept) != 0 ||
		!strings.Contains(errs.String(), "no way to key") {
		t.Errorf("kept %+v, said %q", kept, errs.String())
	}
	errs.Reset()
	pending.again = func() ([]keys.Key, error) {
		return nil, errors.New("boom")
	}
	if kept := pending.unmoved(found, &errs); len(kept) != 0 ||
		!strings.Contains(errs.String(), "keys after the tests: boom") {
		t.Errorf("kept %+v, said %q", kept, errs.String())
	}
}

// realChecked is a module of p and q run with real go, p's test being
// the words given, and what check said on errs, and what status says.
func realChecked(t *testing.T, ptest string) (string, string) {
	t.Helper()
	dir := tree(t, map[string]string{
		"go.mod": goMod,
		"p/p.go": "package p\n",
		"p/p_test.go": "package p\n\nimport (\n\t\"os\"\n" +
			"\t\"testing\"\n)\n\nvar _ = os.Stdout\n\n" +
			"func TestP(t *testing.T) {\n" + ptest + "}\n",
		"q/q.go": "package q\n",
		"q/q_test.go": "package q\n\nimport \"testing\"\n\n" +
			"func TestQ(t *testing.T) {}\n",
	})
	var errs bytes.Buffer
	err := testedAndFiled(dir, blankConfig(), realGo, &bytes.Buffer{},
		&errs, coverAsk{}, false)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	var out bytes.Buffer
	err = status(repoAt(dir), blankConfig(), realGo, &out, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	return errs.String(), out.String()
}

// statusWord is the state status says of a package, from its line.
func statusWord(said, pkg string) string {
	for _, line := range strings.Split(said, "\n") {
		if strings.HasPrefix(line, pkg+" ") {
			return strings.Join(strings.Fields(line)[1:3], " ")
		}
	}
	return ""
}

// a test that rewrites another package's source leaves that package
// with no record, and status does not call it current.
func TestATestChangingAnotherPackageLeavesItUnfiled(t *testing.T) {
	t.Parallel()
	errs, said := realChecked(t, "\terr := os.WriteFile(\"../q/q.go\", "+
		"[]byte(\"package q\\n\\nvar Q = 1\\n\"), 0o600)\n"+
		"\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n")
	if !strings.Contains(errs, "example.com/m/q changed while its "+
		"tests ran") || strings.Contains(errs, "example.com/m/p") {
		t.Errorf("check said %q", errs)
	}
	if got := statusWord(said, "p"); got != "current passed" {
		t.Errorf("p is %q in\n%s", got, said)
	}
	if got := statusWord(said, "q"); got != "never tested" {
		t.Errorf("q is %q in\n%s", got, said)
	}
}

// anti-test: the same modules with a test that changes nothing, and
// both packages are current.
func TestAntiATestChangingNothingLeavesBothCurrent(t *testing.T) {
	t.Parallel()
	errs, said := realChecked(t, "")
	if errs != "" {
		t.Errorf("check said %q", errs)
	}
	for _, pkg := range []string{"p", "q"} {
		if got := statusWord(said, pkg); got != "current passed" {
			t.Errorf("%s is %q in\n%s", pkg, got, said)
		}
	}
}

// afterChecking is the record filed for package name of testedTree after
// check, given go test said what says holds, and whether one was filed.
func afterChecking(t *testing.T, says map[string]string,
	name string) (evidence.Record, bool) {
	t.Helper()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.says = says
	err := testedAndFiled(dir, staleCfg(t), fake.run, &bytes.Buffer{},
		&bytes.Buffer{}, coverAsk{}, false)
	if err != nil {
		t.Fatal(err)
	}
	return filed(t, dir, keyOf(t, dir, staleCfg(t), fake, false, name))
}

// an indented line is a test's log, and is no package's result.
func TestReportOfReadsOnlyALineGoWrote(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"    ok\texample.com/m/c\t0.1s", "\tok  \texample.com/m/c\t0.1s",
		"  FAIL\texample.com/m/c\t0.1s", " ok  \texample.com/m/c\t(cached)",
		"\tFAIL\texample.com/m/c [build failed]",
	} {
		if got, ok := reportOf(line); ok {
			t.Errorf("%q read as %+v", line, got)
		}
	}
	said := "--- FAIL: TestA (0.1s)\n    ok\texample.com/m/c\t0.1s\n" +
		"FAIL\texample.com/m/a\t0.2s\nFAIL\n"
	got := reports(said)
	if len(got) != count.One || got[count.First].pkg != "example.com/m/a" {
		t.Errorf("reports %+v", got)
	}
}

// anti-test: the same lines where go wrote them are read, with a tab
// or spaces after the verdict as go writes it.
func TestAntiReportOfReadsTheLinesAtTheStart(t *testing.T) {
	t.Parallel()
	for line, passed := range map[string]bool{
		"ok  \texample.com/m/c\t0.1s":               true,
		"ok\texample.com/m/c\t(cached)":             true,
		"FAIL\texample.com/m/c\t0.1s":               false,
		"FAIL\texample.com/m/c [build failed]":      false,
		"ok  \texample.com/m/c\t0.1s\tcoverage: 1%": true,
	} {
		got, ok := reportOf(line)
		if !ok || got.pkg != "example.com/m/c" || got.passed != passed {
			t.Errorf("%q: %+v, %v", line, got, ok)
		}
	}
}

// a log line of a failing test that looks like q's result files nothing
// for q, and the failing package is filed failed.
func TestCheckDoesNotFileALogLineAsAResult(t *testing.T) {
	t.Parallel()
	says := map[string]string{"example.com/m/a": "--- FAIL: TestA\n" +
		"    ok\texample.com/m/c\t0.1s\nFAIL\texample.com/m/a\t0.2s\n"}
	if rec, ok := afterChecking(t, says, "c"); ok {
		t.Errorf("c was filed from a log line: %+v", rec)
	}
	if rec, ok := afterChecking(t, says, "a"); !ok || rec.Passed {
		t.Errorf("a: filed %v, %+v", ok, rec)
	}
}

// anti-test: the same line where go wrote it is c's result.
func TestAntiCheckFilesTheLineAtTheStart(t *testing.T) {
	t.Parallel()
	says := map[string]string{"example.com/m/a": "--- FAIL: TestA\n" +
		"ok  \texample.com/m/c\t0.1s\nFAIL\texample.com/m/a\t0.2s\n"}
	if rec, ok := afterChecking(t, says, "c"); !ok || !rec.Passed {
		t.Errorf("c: filed %v, %+v", ok, rec)
	}
}

// ok and FAIL for one package in a run is a failure, in either order.
func TestAPackageSaidOkAndFailIsFiledFailed(t *testing.T) {
	t.Parallel()
	for _, said := range []string{
		"ok  \texample.com/m/c\t0.1s\nFAIL\texample.com/m/c\t0.3s\n",
		"FAIL\texample.com/m/c\t0.3s\nok  \texample.com/m/c\t0.1s\n",
	} {
		rec, ok := afterChecking(t, map[string]string{
			"example.com/m/c": said}, "c")
		if !ok || rec.Passed || rec.Seconds != 0.3 {
			t.Errorf("%q: filed %v, %+v", said, ok, rec)
		}
	}
}

// anti-test: ok twice is ok, and one report of each package is kept
// in the order they were first said.
func TestAntiOnePerPackageKeepsWhatPassedTwice(t *testing.T) {
	t.Parallel()
	got := onePerPackage([]reported{{pkg: "q", passed: true, seconds: 1},
		{pkg: "p", passed: true}, {pkg: "q", passed: true, seconds: 2}})
	if len(got) != 2 || got[count.First].pkg != "q" ||
		!got[count.First].passed || got[count.First].seconds != 1 ||
		got[count.One].pkg != "p" {
		t.Errorf("one report each: %+v", got)
	}
	got = onePerPackage([]reported{{pkg: "q"}, {pkg: "q"}})
	if len(got) != count.One || got[count.First].passed {
		t.Errorf("failed twice: %+v", got)
	}
}

// checkedOne is check on c of testedTree with a pass of seven seconds
// filed for c as it is, c's go test saying what says holds and failing
// when failing, and what happens to the tree while it runs done by
// running. it is the record filed for c under the key it had before.
func checkedOne(t *testing.T, says string, failing bool,
	running func(dir string, args []string)) evidence.Record {
	t.Helper()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	put(t, dir, cfg, fake, "c", evidence.Record{Passed: true,
		Seconds: 7, Coverage: unknown})
	before := keyOf(t, dir, cfg, fake, false, "c")
	fake.says = map[string]string{"example.com/m/c": says}
	if failing {
		fake.failing = map[string]string{"example.com/m/c": says}
	}
	fake.running = running
	err := testedAndFiled(dir, cfg, fake.run, &bytes.Buffer{},
		&bytes.Buffer{}, coverAsk{}, false)
	if failing != (err != nil) {
		t.Fatalf("failing %v, error %v", failing, err)
	}
	rec, ok := filed(t, dir, before)
	if !ok {
		t.Fatal("c has no record under the key it had")
	}
	return rec
}

// a failure is filed under the key made before the tests whether or not
// that key moved, and replaces the pass filed there.
func TestCheckFilesAFailureWhoseKeyMoved(t *testing.T) {
	t.Parallel()
	rec := checkedOne(t, "FAIL\texample.com/m/c\t0.2s\n", true,
		func(dir string, _ []string) {
			change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
		})
	if rec.Passed || rec.Seconds != 0.2 {
		t.Errorf("c is %+v, want failed in 0.2 s", rec)
	}
}

// anti-test: a pass whose key moved is not filed, and the pass filed
// before is as it was; a failure whose key stood is filed as well.
func TestAntiCheckKeepsThePassWhenAPassingKeyMoved(t *testing.T) {
	t.Parallel()
	rec := checkedOne(t, "ok  \texample.com/m/c\t0.2s\n", false,
		func(dir string, _ []string) {
			change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
		})
	if !rec.Passed || rec.Seconds != 7 {
		t.Errorf("c is %+v, want the pass of 7 s", rec)
	}
	rec = checkedOne(t, "FAIL\texample.com/m/c\t0.2s\n", true,
		func(string, []string) {})
	if rec.Passed {
		t.Errorf("c is %+v, want failed", rec)
	}
}

// a failure is filed when the keys cannot be made after the tests; a
// pass is not.
func TestCheckFilesAFailureWhenItCannotKeyAfterTheTests(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	put(t, dir, cfg, fake, "c", evidence.Record{Passed: true,
		Seconds: 7, Coverage: unknown})
	put(t, dir, cfg, fake, "a", evidence.Record{Passed: true,
		Seconds: 7, Coverage: unknown})
	fake.failing = map[string]string{
		"example.com/m/c": "FAIL\texample.com/m/c\t0.2s\n"}
	fake.says = map[string]string{
		"example.com/m/a": "ok  \texample.com/m/a\t0.1s\n"}
	fake.running = func(string, []string) { fake.packages = "{" }
	var errs bytes.Buffer
	err := testedAndFiled(dir, cfg, fake.run, &bytes.Buffer{}, &errs,
		coverAsk{}, false)
	fake.packages = testedListing(t, dir)
	rec, ok := filed(t, dir, keyOf(t, dir, cfg, fake, false, "c"))
	if err == nil || !ok || rec.Passed {
		t.Errorf("c: %v, filed %v, %+v", err, ok, rec)
	}
	if rec, ok := filed(t, dir, keyOf(t, dir, cfg, fake, false,
		"a")); !ok || !rec.Passed || rec.Seconds != 7 {
		t.Errorf("a: filed %v, %+v", ok, rec)
	}
	if !strings.Contains(errs.String(), "keys after the tests") {
		t.Errorf("said %q", errs.String())
	}
}

// safe keeps every failure, in order, and a pass only when its key
// stood; with no way to key again the passes go and are said.
func TestSafeKeepsEveryFailureAndOnlyThePassesThatStood(t *testing.T) {
	t.Parallel()
	found := []reported{{pkg: "p"}, {pkg: "q", passed: true}, {pkg: "r"}}
	var errs bytes.Buffer
	pending := &filing{keyed: map[string]keys.Key{
		"p": {Package: "p", Sum: "1"}, "q": {Package: "q", Sum: "1"},
		"r": {Package: "r", Sum: "1"}}}
	kept := pending.safe(found, &errs)
	if len(kept) != 2 || kept[0].pkg != "p" || kept[1].pkg != "r" ||
		!strings.Contains(errs.String(), "no way to key") {
		t.Errorf("kept %+v, said %q", kept, errs.String())
	}
	pending.again = func() ([]keys.Key, error) {
		return []keys.Key{{Package: "q", Sum: "1"}}, nil
	}
	errs.Reset()
	kept = pending.safe(found, &errs)
	if len(kept) != 3 || kept[2].pkg != "q" || errs.Len() != 0 {
		t.Errorf("kept %+v, said %q", kept, errs.String())
	}
}

// anti-test: only failures and no way to key again: they are all kept,
// and nothing is said, as no key was asked of.
func TestAntiSafeAsksNoKeysForFailures(t *testing.T) {
	t.Parallel()
	var errs bytes.Buffer
	pending := &filing{}
	kept := pending.safe([]reported{{pkg: "p"}}, &errs)
	if len(kept) != count.One || errs.Len() != 0 {
		t.Errorf("kept %+v, said %q", kept, errs.String())
	}
}
