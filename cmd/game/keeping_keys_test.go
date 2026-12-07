package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/mutants"
)

// testKeeping is a keeping over a repository of its own, with the keys
// given, and what it says to errs.
func testKeeping(t *testing.T, byDir map[string]keys.Key,
	why map[string]string) (*keeping, *bytes.Buffer, string) {
	t.Helper()
	dir := t.TempDir()
	said := &bytes.Buffer{}
	return &keeping{store: openStore(t, dir), dir: dir, byDir: byDir,
		why: why, errs: said, now: time.Now, stamp: "20260101T000000Z",
		moved: map[string]string{}, unfiled: map[string]int{},
		unfiledW: map[string]string{}}, said, dir
}

// outcomeOfMutant is a mutant of the package in dir and what became of
// it.
func outcomeOfMutant(dir, state string) mutants.Outcome {
	mutant := mutants.NewMutant(dir+"/x.go", "F", 3, "+", "-", []byte("s"))
	return mutants.NewOutcome(mutant, state, "")
}

// a package with no key has its outcome kept in the run's own file, and
// the last line says how many, which package and why, and where.
func TestAnOutcomeWithNoKeyIsKeptAndTheLastLineSaysSo(t *testing.T) {
	t.Parallel()
	keep, said, dir := testKeeping(t, map[string]keys.Key{},
		map[string]string{"sub": "go list failed"})
	keep.file(outcomeOfMutant("sub/pkg", "killed"))
	keep.file(outcomeOfMutant("sub/pkg", "survived"))
	last := keep.last()
	want := "; 2 outcomes not filed: sub/pkg, go list failed; kept in " +
		filepath.Join(dir, evidence.ResultsFolder, "unkeyed",
			"20260101T000000Z.txt")
	if !strings.Contains(last, want) || !strings.Contains(last,
		"(0 filed, 0 reused)") {
		t.Errorf("the last line is %q, want it to hold %q", last, want)
	}
	kept, err := os.ReadFile(filepath.Join(dir, evidence.ResultsFolder,
		"unkeyed", "20260101T000000Z.txt"))
	if err != nil || strings.Count(string(kept), "\n") != 2 ||
		!strings.Contains(string(kept), "sub/pkg/x.go:3") {
		t.Errorf("the unkeyed file holds %q: %v", kept, err)
	}
	if !strings.Contains(said.String(), "sub/pkg is not filed under a key (go list failed)") {
		t.Errorf("said %q", said.String())
	}
}

// the anti-test: a package that is keyed files its outcomes under its
// key, and the last line has nothing to say of unfiled ones.
func TestAKeyedPackageFilesAndSaysNothingOfUnfiled(t *testing.T) {
	t.Parallel()
	keyed := map[string]keys.Key{"sub/pkg": {Package: "sub/pkg", Sum: "ab"}}
	keep, _, dir := testKeeping(t, keyed, nil)
	keep.file(outcomeOfMutant("sub/pkg", "killed"))
	if last := keep.last(); strings.Contains(last, "not filed") ||
		!strings.Contains(last, "(1 filed, 0 reused)") {
		t.Errorf("the last line is %q", last)
	}
	if _, err := os.Stat(filepath.Join(dir, evidence.ResultsFolder,
		"unkeyed")); err == nil {
		t.Error("an unkeyed folder was made for a keyed package")
	}
}

// the start says each module that cannot be keyed.
func TestTheStartSaysEachModuleThatCannotBeKeyed(t *testing.T) {
	t.Parallel()
	keep, said, _ := testKeeping(t, nil, map[string]string{"sub": "no go"})
	keep.sayUnkeyedModules()
	if !strings.Contains(said.String(), "module sub cannot be keyed: no go") {
		t.Errorf("said %q", said.String())
	}
}

// a package keyed from other bytes than were copied is neither filed
// nor reused this run, and is said: an outcome already filed under the
// key it was keyed by is not taken.
func TestAPackageChangedBetweenKeyingAndCopyingIsNeitherFiledNorReused(
	t *testing.T) {
	t.Parallel()
	was := keys.Key{Package: "pkg", Sum: "ab"}
	keep, said, _ := testKeeping(t, map[string]keys.Key{"pkg": was}, nil)
	keep.rekey = func() (map[string]keys.Key, map[string]string) {
		return map[string]keys.Key{"pkg": {Package: "pkg", Sum: "cd"}}, nil
	}
	mutant := outcomeOfMutant("pkg", "killed").Mutant()
	made := evidence.Outcome{Package: "pkg", Sum: "ab",
		Mutant: keep.sumOf(mutant, was), Name: mutant.Name(),
		State: "killed"}
	if _, err := keep.store.FileOutcome(made); err != nil {
		t.Fatal(err)
	}
	if _, reusable := keep.know(mutant); !reusable {
		t.Fatal("a filed kill was not reusable before the recheck")
	}
	keep.recheck()
	if _, reusable := keep.know(mutant); reusable {
		t.Error("an outcome of a moved package was reused")
	}
	keep.file(outcomeOfMutant("pkg", "survived"))
	if !strings.Contains(keep.last(), "1 outcomes not filed: pkg, "+
		movedWhy) || !strings.Contains(said.String(),
		"pkg: "+movedWhy) {
		t.Errorf("the last line %q, said %q", keep.last(), said.String())
	}
}

// the anti-test: a package keyed from the bytes copied is filed and
// reused as usual.
func TestAPackageUnchangedBetweenKeyingAndCopyingIsKept(t *testing.T) {
	t.Parallel()
	was := keys.Key{Package: "pkg", Sum: "ab"}
	keep, said, _ := testKeeping(t, map[string]keys.Key{"pkg": was}, nil)
	keep.rekey = func() (map[string]keys.Key, map[string]string) {
		return map[string]keys.Key{"pkg": was}, nil
	}
	keep.recheck()
	keep.file(outcomeOfMutant("pkg", "killed"))
	if said.Len() != 0 || !strings.Contains(keep.last(), "(1 filed") {
		t.Errorf("said %q, last %q", said.String(), keep.last())
	}
}

// what lies beside the tree is in the mutant's sum: an outcome filed
// under one digest is not found under another.
func TestAnEditBesideTheTreeIsNotReusedFromBefore(t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "pkg", Sum: "ab"}
	keep, _, _ := testKeeping(t, map[string]keys.Key{"pkg": key}, nil)
	keep.beside("aaaa", nil)
	keep.file(outcomeOfMutant("pkg", "killed"))
	mutant := outcomeOfMutant("pkg", "killed").Mutant()
	if _, reusable := keep.know(mutant); !reusable {
		t.Fatal("an outcome was not reused under its own digest")
	}
	keep.beside("bbbb", nil)
	if _, reusable := keep.know(mutant); reusable {
		t.Error("an outcome was reused after what lies beside the tree changed")
	}
	if keep.sumOf(mutant, key) == "" {
		t.Error("no sum")
	}
}

// a package keyed by a nested module's path is found by its directory
// from the root.
func TestAPackageOfANestedModuleIsFoundByItsDirectory(t *testing.T) {
	t.Parallel()
	if got := dirOfPackage("example.com/outer/inner", "inner",
		"example.com/outer/inner/pkg/deep"); got != "inner/pkg/deep" {
		t.Errorf("the directory is %q", got)
	}
	if got := dirOfPackage("m", ".", "m"); got != "." {
		t.Errorf("the root's directory is %q", got)
	}
	keep, _, _ := testKeeping(t, nil, map[string]string{".": "root",
		"inner": "inner's"})
	if got := keep.whyUnkeyed("inner/pkg"); got != "inner's" {
		t.Errorf("the nearest module said %q", got)
	}
	if got := keep.whyUnkeyed("other"); got != "root" {
		t.Errorf("the root said %q", got)
	}
}

// the survivors --again runs are those whose newest outcome, under any
// key, is survived: a short run later does not hide an older full run's
// survivors, and a mutant a later run killed is not one.
func TestBareAgainReadsTheSurvivorsOfEveryRun(t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "pkg", Sum: "cc"}
	keep, said, _ := testKeeping(t, map[string]keys.Key{"pkg": key}, nil)
	old := time.Unix(1000, 0).UTC()
	later := time.Unix(2000, 0).UTC()
	for _, made := range []evidence.Outcome{
		{Sum: "aa", Mutant: "01", Name: "n1", State: "survived", When: old},
		{Sum: "aa", Mutant: "02", Name: "n2", State: "survived", When: old},
		{Sum: "aa", Mutant: "03", Name: "n3", State: "killed", When: old},
		{Sum: "bb", Mutant: "04", Name: "n3", State: "killed", When: later},
		{Sum: "bb", Mutant: "05", Name: "n2", State: "killed", When: later},
	} {
		made.Package = "pkg"
		if _, err := keep.store.FileOutcome(made); err != nil {
			t.Fatal(err)
		}
	}
	again, err := keep.survivors()
	if err != nil || len(again) != 1 || !again["n1"] {
		t.Errorf("again is %v, %v", again, err)
	}
	if !strings.Contains(said.String(), "--again runs 1 survivors: "+
		"1 from run aa") {
		t.Errorf("said %q", said.String())
	}
}

// the anti-test: with the older run's survivor killed by the newer one,
// and nothing else filed, there is nothing to run, but something was
// filed, so it is no error; with nothing filed it is.
func TestBareAgainWithAllSurvivorsKilledIsEmptyAndNothingFiledIsAnError(
	t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "pkg", Sum: "cc"}
	keep, _, _ := testKeeping(t, map[string]keys.Key{"pkg": key}, nil)
	if _, err := keep.survivors(); err == nil {
		t.Error("nothing filed was no error")
	}
	for _, made := range []evidence.Outcome{
		{Sum: "aa", Mutant: "01", Name: "n1", State: "survived",
			When: time.Unix(1, 0).UTC()},
		{Sum: "bb", Mutant: "02", Name: "n1", State: "killed",
			When: time.Unix(2, 0).UTC()},
	} {
		made.Package = "pkg"
		if _, err := keep.store.FileOutcome(made); err != nil {
			t.Fatal(err)
		}
	}
	again, err := keep.survivors()
	if err != nil || len(again) != count.Nothing {
		t.Errorf("again is %v, %v", again, err)
	}
}

// a module nested under the root has its packages keyed and its
// outcomes filed, under the nested module's own path.
func TestANestedModuleIsKeyedAndItsOutcomesAreFiled(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := tinyTree(t)
	write := map[string]string{
		"sub/go.mod":      "module subtiny\n\ngo 1.26\n",
		"sub/sub.go":      "package sub\n\nfunc Two() int { return 1 + 1 }\n",
		"sub/sub_test.go": subTest,
	}
	for name, text := range write {
		path := filepath.Join(tiny, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keptRun(t, tiny)
	found := false
	for _, path := range outcomeFiles(t, tiny) {
		found = found || strings.Contains(path, filepath.Join("results",
			"subtiny")+string(filepath.Separator))
	}
	if !found {
		t.Errorf("no outcome of the nested module was filed: %v",
			outcomeFiles(t, tiny))
	}
}

// subTest is the nested module's test.
const subTest = `package sub

import "testing"

func TestTwo(t *testing.T) {
	if Two() != 2 {
		t.Fatal(Two())
	}
}
`
