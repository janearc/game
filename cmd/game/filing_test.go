package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
)

// testedModule is example.com/m, gateTree's module, with packages a, b
// and c, each with a test, a's tests importing rapid and linking b.
const testedModule = "example.com/m"

// testedNames is the packages of testedTree, in order.
var testedNames = []string{"a", "b", "c"}

// testedTree is a module of testedNames, each a file and a test.
func testedTree(t *testing.T) string {
	t.Helper()
	files := map[string]string{"go.mod": goMod}
	for _, name := range testedNames {
		files[name+"/"+name+".go"] = "package " + name + "\n"
		files[name+"/"+name+"_test.go"] = "package " + name + "\n"
	}
	return tree(t, files)
}

// testedListing is what go list -deps -test -json says of testedTree at
// dir: each package, and its test main linking it, b too for a.
func testedListing(t *testing.T, dir string) string {
	t.Helper()
	mod := &keys.Mod{Path: testedModule, Dir: dir, Main: true}
	var listed bytes.Buffer
	for _, name := range testedNames {
		path := testedModule + "/" + name
		pkg := keys.Package{ImportPath: path, Module: mod,
			Dir: filepath.Join(dir, name), GoFiles: []string{name + ".go"},
			TestGoFiles: []string{name + "_test.go"}}
		deps := []string{path + " [" + path + ".test]"}
		if name == "a" {
			pkg.TestImports = []string{"pgregory.net/rapid"}
			deps = append(deps, testedModule+"/b")
		}
		main := keys.Package{ImportPath: path + ".test", Deps: deps}
		for _, one := range []keys.Package{pkg, main} {
			raw, err := json.Marshal(one)
			if err != nil {
				t.Fatal(err)
			}
			listed.Write(append(raw, '\n'))
		}
	}
	return listed.String()
}

// testedFake is a goFake for testedTree at dir, a in the rapid group.
func testedFake(t *testing.T, dir string) *goFake {
	t.Helper()
	return &goFake{packages: testedListing(t, dir),
		listing: "example.com/m/a [pgregory.net/rapid] []\n" +
			"example.com/m/b [] []\nexample.com/m/c [] []\n"}
}

// keyOf is the key testKeys makes of one package of testedTree.
func keyOf(t *testing.T, dir string, cfg config.Config, fake *goFake,
	measured bool, name string) keys.Key {
	t.Helper()
	made, err := testKeys(dir, cfg, fake.run, measured)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(made, func(key keys.Key) bool {
		return key.Package == testedModule+"/"+name
	})
	if at < count.Nothing {
		t.Fatalf("no key for %s in %v", name, made)
	}
	return made[at]
}

// filed is the record filed for one package of testedTree under key.
func filed(t *testing.T, dir string, key keys.Key) (evidence.Record, bool) {
	t.Helper()
	store, err := evidence.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rec, ok, err := store.Get(key.Package, key.Sum)
	if err != nil {
		t.Fatal(err)
	}
	return rec, ok
}

func TestTestsAskedIsThePlainGroupWithoutPaths(t *testing.T) {
	t.Parallel()
	got := testsAsked(dotted(t, "rapid checks 2"), true)
	want := []string{"test", "-coverprofile"}
	if !slices.Equal(got.Flags, want) || got.RapidChecks != 2 ||
		got.Environ != nil {
		t.Errorf("asked %+v, want flags %q and 2 checks", got, want)
	}
}

// anti-test: unmeasured, there is no profile flag, and no rapid line is
// no checks.
func TestAntiTestsAskedUnmeasuredHasNoProfile(t *testing.T) {
	t.Parallel()
	got := testsAsked(blankConfig(), false)
	if !slices.Equal(got.Flags, []string{"test"}) ||
		count.Positive(got.RapidChecks) {
		t.Errorf("asked %+v", got)
	}
}

func TestReportOfReadsGoTestsLines(t *testing.T) {
	t.Parallel()
	for _, each := range []struct {
		line string
		want reported
	}{
		{"ok  \tex.com/a\t0.512s", reported{"ex.com/a", true, 0.512,
			unknown}},
		{"ok  \tex.com/a\t(cached)\tcoverage: 75.5% of statements",
			reported{"ex.com/a", true, unknown, 75.5}},
		{"FAIL\tex.com/b\t2.1s", reported{"ex.com/b", false, 2.1,
			unknown}},
		{"FAIL\tex.com/b [build failed]", reported{"ex.com/b", false,
			unknown, unknown}},
		{"ok  \tex.com/a\t0.1s\tcoverage: [no statements]",
			reported{"ex.com/a", true, 0.1, unknown}},
	} {
		got, ok := reportOf(each.line)
		if !ok || got != each.want {
			t.Errorf("%q: %+v, %v, want %+v", each.line, got, ok,
				each.want)
		}
	}
}

// anti-test: the lines that are not a package's ok or FAIL are not
// reports.
func TestAntiReportOfRefusesOtherLines(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"FAIL", "?   \tex.com/a\t[no test files]",
		"--- FAIL: TestX (0.00s)", "\tex.com/a\t\tcoverage: 0.0% of " +
			"statements", "ok  \t", "",
	} {
		if got, ok := reportOf(line); ok {
			t.Errorf("%q read as %+v", line, got)
		}
	}
	said := "--- FAIL: TestX\nFAIL\tex.com/b\t0.2s\nFAIL\n" +
		"ok  \tex.com/a\t(cached)\n"
	got := reports(said)
	if len(got) != 2 || got[count.First].pkg != "ex.com/b" ||
		got[count.One].pkg != "ex.com/a" {
		t.Errorf("reports %+v", got)
	}
}

// a line as go writes it is read back as it was written: the package,
// the verdict, the seconds unless cached, the coverage when measured.
func TestReportOfReadsWhatGoWrites(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(draw *rapid.T) {
		pkg := rapid.StringMatching(`[a-z][a-z0-9./]{0,20}`).Draw(draw,
			"package")
		passed := rapid.Bool().Draw(draw, "passed")
		millis := rapid.IntRange(count.Nothing, 1e6).Draw(draw, "ms")
		cached := passed && rapid.Bool().Draw(draw, "cached")
		measured := rapid.Bool().Draw(draw, "measured")
		tenths := rapid.IntRange(count.Nothing, 1000).Draw(draw, "cover")
		want := reported{pkg: pkg, passed: passed,
			seconds: float64(millis) / 1e3, coverage: unknown}
		line := "FAIL\t" + pkg
		if passed {
			line = "ok  \t" + pkg
		}
		when := fmt.Sprintf("\t%.3fs", want.seconds)
		if cached {
			when, want.seconds = "\t(cached)", unknown
		}
		line += when
		if measured {
			want.coverage = float64(tenths) / 10
			line += fmt.Sprintf("\tcoverage: %.1f%% of statements",
				want.coverage)
		}
		got, ok := reportOf(line)
		if !ok || got != want {
			draw.Fatalf("%q: %+v, want %+v", line, got, want)
		}
	})
}

// check files each package go reported under the key made before the
// tests: a passed with its seconds, b failed and filed all the same,
// and c, which go did not report, not filed.
func TestCheckFilesWhatGoReported(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.says = map[string]string{
		"example.com/m/a": "ok  \texample.com/m/a\t0.512s\n"}
	fake.failing = map[string]string{"example.com/m/b": "--- FAIL: " +
		"TestB\nFAIL\texample.com/m/b\t0.2s\nFAIL\n"}
	cfg := dotted(t, "rapid checks 2")
	if err := check(repoAt(dir), cfg, fake.run, &bytes.Buffer{}); err == nil {
		t.Fatal("check passed with b failing")
	}
	for _, each := range []struct {
		name    string
		passed  bool
		seconds float64
	}{{"a", true, 0.512}, {"b", false, 0.2}} {
		rec, ok := filed(t, dir, keyOf(t, dir, cfg, fake, false, each.name))
		if !ok || rec.Passed != each.passed ||
			rec.Seconds != each.seconds || rec.Coverage != unknown {
			t.Errorf("%s: filed %v, %+v", each.name, ok, rec)
		}
	}
	if _, ok := filed(t, dir, keyOf(t, dir, cfg, fake, false, "c")); ok {
		t.Error("c was filed and go never reported it")
	}
}

// measured, the coverage on the line is filed; a cached line files
// unknown seconds when nothing was filed, and leaves what was.
func TestCheckFilesCoverageAndLeavesWhatWasFiled(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.profiles = map[string]string{"./...": "mode: set\n" +
		"example.com/m/a/a.go:1.1,2.2 1 1\n"}
	fake.says = map[string]string{"./...": "ok  \texample.com/m/a\t" +
		"(cached)\tcoverage: 75.0% of statements\nok  \texample.com/m/" +
		"b\t(cached)\tcoverage: 50.0% of statements\n"}
	cfg := blankConfig()
	before := keyOf(t, dir, cfg, fake, true, "b")
	store, err := evidence.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = store.Put(evidence.Record{Key: before, Passed: true,
		Seconds: 3, Coverage: 50})
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	err = argsCheckBy(t, dir, cfg, []string{"--cover"}, fake.run,
		&bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := filed(t, dir, keyOf(t, dir, cfg, fake, true, "a"))
	if !ok || rec.Coverage != 75 || rec.Seconds != unknown {
		t.Errorf("a: filed %v, %+v", ok, rec)
	}
	if rec, _ := filed(t, dir, before); rec.Seconds != 3 {
		t.Errorf("b's record was not left: %+v", rec)
	}
}

// anti-test: keyed unmeasured, a measured run's record is under another
// key, so the measure is part of what is asked.
func TestAntiAMeasuredRunIsAnotherKey(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	plain := keyOf(t, dir, blankConfig(), fake, false, "a")
	measured := keyOf(t, dir, blankConfig(), fake, true, "a")
	moved := measured.Moved(plain)
	if len(moved) != count.One || moved[count.First].String() !=
		"Flag flags" {
		t.Errorf("moved %v", moved)
	}
}

// filing never fails a check: a store that cannot be written is a
// warning, and the check that passed passes.
func TestAStoreThatCannotBeWrittenIsAWarning(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	blocking := filepath.Join(dir, config.Game5)
	if err := os.WriteFile(blocking, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := testedFake(t, dir)
	fake.says = map[string]string{"./...": "ok  \texample.com/m/a\t1s\n"}
	if err := check(repoAt(dir), blankConfig(), fake.run,
		&bytes.Buffer{}); err != nil {
		t.Errorf("filing failed the check: %v", err)
	}
	pending := beforeTests(dir, blankConfig(), fake.run, false,
		&bytes.Buffer{})
	pending.hear(fake.says["./..."])
	var errs bytes.Buffer
	pending.file(time.Now(), &errs)
	if !strings.HasPrefix(errs.String(), "check: not filed: ") {
		t.Errorf("said %q", errs.String())
	}
	pending.dir = filepath.Join(dir, "nowhere")
	errs.Reset()
	pending.file(time.Now(), &errs)
	if !strings.HasPrefix(errs.String(), "check: not filed: ") {
		t.Errorf("a store not there: said %q", errs.String())
	}
}

// anti-test: keys that cannot be made file nothing and say why, and the
// check's own result stands.
func TestAntiNoKeysFilesNothing(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.packages = "{"
	fake.says = map[string]string{"./...": "ok  \texample.com/m/a\t1s\n"}
	var errs bytes.Buffer
	pending := beforeTests(dir, blankConfig(), fake.run, false, &errs)
	if !strings.Contains(errs.String(), "check: not filed: go list json") {
		t.Errorf("said %q", errs.String())
	}
	if err := check(repoAt(dir), blankConfig(), fake.run,
		&bytes.Buffer{}); err != nil {
		t.Errorf("no keys failed the check: %v", err)
	}
	pending.hear(fake.says["./..."])
	pending.file(time.Now(), &errs)
	if _, err := os.Stat(filepath.Join(dir, config.Game5)); err == nil {
		t.Error("filed with no keys")
	}
}
