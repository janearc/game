package evidence_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
)

// testing is the folder of the store under a repository, as a path.
const resultsDir = ".game5/testing/results"

// pkgA is an import path of more than one folder.
const pkgA = "example.com/m/internal/a"

// sumOne and sumTwo are sums of the length keys make.
var (
	sumOne = strings.Repeat("a1", 32)
	sumTwo = strings.Repeat("b2", 32)
	sumTre = strings.Repeat("c3", 32)
)

// at is a time, in seconds after an epoch.
func at(seconds int) time.Time {
	return time.Unix(int64(seconds), 0).UTC()
}

// record is a record for a package and sum, run at a time.
func record(pkg, sum string, when time.Time) evidence.Record {
	return evidence.Record{
		Key: keys.Key{Package: pkg, Sum: sum, Inputs: []keys.Input{
			{Kind: keys.GoVersion, Name: "go", Digest: "d0"},
			{Kind: keys.Source, Name: "a/a.go", Digest: "d1"},
			{Kind: keys.Source, Name: "a/b.go", Digest: "d2"},
		}},
		Passed: true, Seconds: 1.5, Coverage: 87.5,
		Go: "go1.27.3", When: when,
	}
}

// open is a store on a fresh repository, closed with the test.
func open(t *testing.T) (*evidence.Store, string) {
	t.Helper()
	repo := t.TempDir()
	store, err := evidence.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store, repo
}

// same is whether two records are equal, times by instant.
func same(one, other evidence.Record) bool {
	return one.When.Equal(other.When) && one.Passed == other.Passed &&
		one.Seconds == other.Seconds && one.Coverage == other.Coverage &&
		one.Go == other.Go && one.Key.Package == other.Key.Package &&
		one.Key.Sum == other.Key.Sum &&
		len(one.Key.Inputs) == len(other.Key.Inputs) &&
		sameInputs(one.Key.Inputs, other.Key.Inputs)
}

// sameInputs is whether two lists of inputs are equal, in order.
func sameInputs(one, other []keys.Input) bool {
	for i := range one {
		if one[i] != other[i] {
			return false
		}
	}
	return true
}

// filed is the path of a record's file in a repository.
func filed(repo, pkg, sum string) string {
	return filepath.Join(repo, resultsDir, filepath.FromSlash(pkg),
		sum+".json")
}

func TestPutThenGet(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	want := record(pkgA, sumOne, at(10))
	if err := store.Put(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Get(pkgA, sumOne)
	if err != nil || !ok {
		t.Fatalf("get: ok %v, err %v", ok, err)
	}
	if !same(got, want) {
		t.Errorf("got %+v, put %+v", got, want)
	}
	if _, err := os.Stat(filed(repo, pkgA, sumOne)); err != nil {
		t.Errorf("the record is not at its path: %v", err)
	}
}

func TestAntiGetOfAnotherSumIsAbsent(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if err := store.Put(record(pkgA, sumOne, at(10))); err != nil {
		t.Fatal(err)
	}
	_, ok, err := store.Get(pkgA, sumTwo)
	if ok || err != nil {
		t.Errorf("another sum: ok %v, err %v", ok, err)
	}
	_, ok, err = store.Get("example.com/m/b", sumOne)
	if ok || err != nil {
		t.Errorf("another package: ok %v, err %v", ok, err)
	}
}

func TestOpenCreatesNothing(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	_, ok, err := store.Latest(pkgA)
	if ok || err != nil {
		t.Errorf("latest of an empty repo: ok %v, err %v", ok, err)
	}
	entries, _ := os.ReadDir(repo)
	if len(entries) != count.Nothing {
		t.Errorf("open and latest made %d entries", len(entries))
	}
}

func TestAntiPutCreatesTheStore(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".game5")); err != nil {
		t.Errorf("put made no store: %v", err)
	}
}

func TestOpenOfNothingFails(t *testing.T) {
	t.Parallel()
	_, err := evidence.Open(filepath.Join(t.TempDir(), "absent"))
	if err == nil {
		t.Error("opened a repository that is not there")
	}
}

func TestLatestOfThree(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	for _, rec := range []evidence.Record{
		record(pkgA, sumOne, at(20)),
		record(pkgA, sumTwo, at(30)),
		record(pkgA, sumTre, at(10)),
		record("example.com/m/other", sumOne, at(99)),
	} {
		if err := store.Put(rec); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := store.Latest(pkgA)
	if err != nil || !ok || got.Key.Sum != sumTwo {
		t.Errorf("latest: sum %.4s, ok %v, err %v", got.Key.Sum, ok, err)
	}
}

func TestAntiLatestFollowsWhenNotPutOrder(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	for _, rec := range []evidence.Record{
		record(pkgA, sumTwo, at(30)),
		record(pkgA, sumTre, at(10)),
		record(pkgA, sumOne, at(20)),
	} {
		if err := store.Put(rec); err != nil {
			t.Fatal(err)
		}
	}
	got, _, _ := store.Latest(pkgA)
	if got.Key.Sum != sumTwo {
		t.Errorf("latest is the last put, %.4s", got.Key.Sum)
	}
}

func TestLatestOfEqualTimesIsTheLargerSum(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	for _, sum := range []string{sumTwo, sumOne} {
		if err := store.Put(record(pkgA, sum, at(5))); err != nil {
			t.Fatal(err)
		}
	}
	got, _, _ := store.Latest(pkgA)
	if got.Key.Sum != sumTwo {
		t.Errorf("a tie went to %.4s", got.Key.Sum)
	}
}

func TestARecordIsNeverEdited(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	first := record(pkgA, sumOne, at(10))
	later := record(pkgA, sumOne, at(20))
	later.Seconds = 99
	for _, rec := range []evidence.Record{first, later} {
		if err := store.Put(rec); err != nil {
			t.Fatalf("a key put twice is an error: %v", err)
		}
	}
	got, _, _ := store.Get(pkgA, sumOne)
	if !same(got, first) {
		t.Errorf("the first record was edited: %+v", got)
	}
	left, _ := os.ReadDir(filepath.Dir(filed(repo, pkgA, sumOne)))
	if len(left) != count.One {
		t.Errorf("%d files beside the record", len(left))
	}
}

func TestAntiAChangedKeyIsANewFile(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if err := store.Put(record(pkgA, sumOne, at(10))); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(record(pkgA, sumTwo, at(20))); err != nil {
		t.Fatal(err)
	}
	for _, sum := range []string{sumOne, sumTwo} {
		if _, ok, _ := store.Get(pkgA, sum); !ok {
			t.Errorf("record %.4s is gone", sum)
		}
	}
}

func TestTheGitignoreIsWrittenOnceAndTheProjectsIsUntouched(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	own := filepath.Join(repo, ".gitignore")
	if err := os.WriteFile(own, []byte("bin/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(repo, resultsDir, ".gitignore")
	got, err := os.ReadFile(mark)
	if err != nil || string(got) != "*\n" {
		t.Fatalf("the store's .gitignore: %q, %v", got, err)
	}
	// a person's edit of it stands: it is not written again
	if err := os.WriteFile(mark, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(record(pkgA, sumTwo, at(2))); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(mark)
	if string(got) != "mine\n" {
		t.Errorf("the store's .gitignore was written again: %q", got)
	}
	got, _ = os.ReadFile(own)
	if string(got) != "bin/\n" {
		t.Errorf("the project's .gitignore changed: %q", got)
	}
}

func TestAntiNoPutNoGitignore(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	store.Get(pkgA, sumOne)
	store.Latest(pkgA)
	_, err := os.Stat(filepath.Join(repo, resultsDir, ".gitignore"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a read wrote a .gitignore: %v", err)
	}
}

func TestIgnoreMarksTheOtherFolders(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	for _, folder := range []string{"coverage", "ast"} {
		if err := store.Ignore(folder); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(repo, ".game5", "testing",
			folder, ".gitignore"))
		if err != nil || string(got) != "*\n" {
			t.Errorf("%s: %q, %v", folder, got, err)
		}
	}
}

func TestAntiIgnoreRefusesAFolderItDoesNotKnow(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Ignore("../../elsewhere"); err == nil {
		t.Error("ignored a folder it does not keep")
	}
	if _, err := os.Stat(filepath.Join(repo, ".game5")); err == nil {
		t.Error("a refused folder made the store")
	}
}

// damage writes bytes where a record would be filed.
func damage(t *testing.T, repo, pkg, sum, text string) string {
	t.Helper()
	where := filed(repo, pkg, sum)
	if err := os.MkdirAll(filepath.Dir(where), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(where, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return where
}

func TestADamagedFileIsAbsentWithAWarning(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "{", `{"Package": 3}`, "null\n"} {
		store, repo := open(t)
		damage(t, repo, pkgA, sumOne, text)
		rec, ok, err := store.Get(pkgA, sumOne)
		if ok || !evidence.IsWarning(err) {
			t.Errorf("%q: ok %v, err %v", text, ok, err)
		}
		if rec.Passed {
			t.Errorf("%q: a damaged file passed", text)
		}
	}
}

func TestAntiADamagedFileIsNotAPass(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	good := record(pkgA, sumOne, at(1))
	if err := store.Put(good); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filed(repo, pkgA, sumOne))
	where := damage(t, repo, pkgA, sumTwo, string(raw[:len(raw)/2]))
	if _, ok, _ := store.Get(pkgA, sumTwo); ok {
		t.Errorf("half a record at %s was read as a result", where)
	}
	if _, ok, err := store.Get(pkgA, sumOne); !ok || err != nil {
		t.Errorf("the whole one: ok %v, err %v", ok, err)
	}
}

func TestARecordOfAnotherKeyIsNotUsed(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filed(repo, pkgA, sumOne))
	damage(t, repo, pkgA, sumTwo, string(raw))
	_, ok, err := store.Get(pkgA, sumTwo)
	if ok || !evidence.IsWarning(err) {
		t.Errorf("copied under another name: ok %v, err %v", ok, err)
	}
}

func TestAFolderWhereARecordShouldBeIsAWarning(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	where := filed(repo, pkgA, sumOne)
	if err := os.MkdirAll(filepath.Join(where, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, ok, err := store.Get(pkgA, sumOne)
	if ok || !evidence.IsWarning(err) {
		t.Errorf("ok %v, err %v", ok, err)
	}
	// filing over it fails, and the failure is not a warning
	err = store.Put(record(pkgA, sumOne, at(1)))
	if err == nil || evidence.IsWarning(err) {
		t.Errorf("put over a folder: %v", err)
	}
	left, _ := os.ReadDir(filepath.Dir(where))
	if len(left) != count.One {
		t.Errorf("a temporary file was left: %d entries", len(left))
	}
}

func TestPutReplacesADamagedFile(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damage(t, repo, pkgA, sumOne, "{")
	want := record(pkgA, sumOne, at(3))
	if err := store.Put(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Get(pkgA, sumOne)
	if !ok || err != nil || !same(got, want) {
		t.Errorf("not healed: ok %v, err %v", ok, err)
	}
}

func TestLatestSkipsADamagedFileAndSaysSo(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Fatal(err)
	}
	damage(t, repo, pkgA, sumTwo, "{")
	// never a record: not read, not warned about
	damage(t, repo, pkgA, "notes", "hello")
	if err := os.WriteFile(filepath.Join(filepath.Dir(filed(repo, pkgA, sumOne)), "x.txt"),
		nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Latest(pkgA)
	if !ok || got.Key.Sum != sumOne {
		t.Errorf("latest: sum %.4s, ok %v", got.Key.Sum, ok)
	}
	if !evidence.IsWarning(err) {
		t.Errorf("no warning for the damaged file: %v", err)
	}
	var warning evidence.Warning
	if !errors.As(err, &warning) ||
		!strings.HasSuffix(warning.Path(), sumTwo+".json") ||
		warning.Says() == "" {
		t.Errorf("the warning does not name the file: %v", err)
	}
}

func TestAntiLatestOfOnlyDamageIsAbsent(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damage(t, repo, pkgA, sumOne, "{")
	_, ok, err := store.Latest(pkgA)
	if ok || !evidence.IsWarning(err) {
		t.Errorf("ok %v, err %v", ok, err)
	}
}

func TestIsWarning(t *testing.T) {
	t.Parallel()
	_, repo := open(t)
	store, _ := evidence.Open(repo)
	damage(t, repo, pkgA, sumOne, "{")
	_, _, warn := store.Get(pkgA, sumOne)
	if evidence.IsWarning(nil) || !evidence.IsWarning(warn) ||
		!evidence.IsWarning(errors.Join(warn, warn)) {
		t.Error("a warning is not one, or nil is")
	}
	if evidence.IsWarning(errors.New("disk")) ||
		evidence.IsWarning(errors.Join(warn, errors.New("disk"))) {
		t.Error("a failure is a warning")
	}
}

func TestASymlinkOutOfTheProjectIsNotWrittenThrough(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".game5"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(repo, ".game5", "testing")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(record(pkgA, sumOne, at(1))); err == nil {
		t.Error("put through a link out of the project succeeded")
	}
	if err := store.Ignore("coverage"); err == nil {
		t.Error("ignore through a link out of the project succeeded")
	}
	if _, _, err := store.Latest(pkgA); err == nil {
		t.Error("latest read through a link out of the project")
	}
	left, _ := os.ReadDir(outside)
	if len(left) != count.Nothing {
		t.Errorf("%d entries were written outside", len(left))
	}
}

func TestAntiASymlinkWithinTheProjectIsFollowed(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	inside := filepath.Join(repo, "elsewhere")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".game5"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../elsewhere",
		filepath.Join(repo, ".game5", "testing")); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Errorf("a link that stays inside is refused: %v", err)
	}
}

func TestNothingIsWrittenToHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	store, _ := open(t)
	for i, sum := range []string{sumOne, sumTwo} {
		if err := store.Put(record(pkgA, sum, at(i))); err != nil {
			t.Fatal(err)
		}
	}
	store.Get(pkgA, sumOne)
	store.Latest(pkgA)
	store.Ignore("coverage")
	entries, _ := os.ReadDir(home)
	if len(entries) != count.Nothing {
		t.Errorf("home holds %d entries", len(entries))
	}
}

func TestAntiHomeIsWhereItWasTold(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != count.One {
		t.Error("the check of home cannot see a file in it")
	}
}

func TestNamesThatAreNotKeysAreRefused(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	for _, pkg := range []string{"", ".", "..", "../x", "/abs", "a/../..",
		`a\b`} {
		if err := store.Put(record(pkg, sumOne, at(1))); err == nil {
			t.Errorf("put of package %q", pkg)
		}
		if _, _, err := store.Get(pkg, sumOne); err == nil {
			t.Errorf("get of package %q", pkg)
		}
		if _, _, err := store.Latest(pkg); err == nil {
			t.Errorf("latest of package %q", pkg)
		}
	}
	for _, sum := range []string{"", "../x", "zz", "abc"} {
		if _, _, err := store.Get(pkgA, sum); err == nil {
			t.Errorf("get of sum %q", sum)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".game5")); err == nil {
		t.Error("a refused name made the store")
	}
}

func TestARecordThatCannotBeWrittenIsAnError(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	bad := record(pkgA, sumOne, at(1))
	bad.Seconds = nan()
	if err := store.Put(bad); err == nil {
		t.Error("a record json cannot hold was put")
	}
	if _, ok, _ := store.Get(pkgA, sumOne); ok {
		t.Error("the refused record was filed")
	}
}

func TestAFileWhereAFolderShouldBeIsAnError(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damage(t, repo, "example.com/m/x", sumOne, "{")
	// a file stands where the package's folder should be
	file := filepath.Join(repo, resultsDir, "example.com", "m", "y")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Latest("example.com/m/y"); err == nil {
		t.Error("a file where a folder should be was listed")
	}
	if err := store.Put(record("example.com/m/y", sumOne, at(1))); err == nil {
		t.Error("put under a file succeeded")
	}
}

func TestAFolderThatCannotBeWrittenIsAnError(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(filed(repo, pkgA, sumOne))
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if err := store.Put(record(pkgA, sumTwo, at(2))); err == nil {
		t.Error("put into a folder that cannot be written")
	}
	if _, ok, _ := store.Get(pkgA, sumTwo); ok {
		t.Error("a failed put left a record")
	}
	// a store that cannot be made at all
	other, repo2 := open(t)
	if err := os.Mkdir(filepath.Join(repo2, ".game5"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo2, ".game5", "testing"),
		0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Chmod(filepath.Join(repo2, ".game5", "testing"), 0o755)
	})
	if err := other.Put(record(pkgA, sumOne, at(1))); err == nil {
		t.Error("put where the store cannot be made")
	}
}

func TestAntiAWritableFolderTakesThePut(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Errorf("put: %v", err)
	}
}

func TestAWarningSaysFileAndWhat(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damage(t, repo, pkgA, sumOne, "{")
	_, _, err := store.Get(pkgA, sumOne)
	want := ".game5/testing/results/" + pkgA + "/" + sumOne + ".json: "
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("the warning reads %v", err)
	}
}

func TestAFileThatCannotBeReadIsAFailureNotAWarning(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	where := damage(t, repo, pkgA, sumOne, "{")
	if err := os.Chmod(where, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(where, 0o644) })
	_, ok, err := store.Get(pkgA, sumOne)
	if ok || err == nil || evidence.IsWarning(err) {
		t.Errorf("ok %v, err %v", ok, err)
	}
	if err := store.Put(record(pkgA, sumOne, at(1))); err == nil {
		t.Error("put went on past a file it could not read")
	}
	_, ok, err = store.Latest(pkgA)
	if ok || err == nil || evidence.IsWarning(err) {
		t.Errorf("latest: ok %v, err %v", ok, err)
	}
}

// putTwice is what is filed under one key after two records are put,
// the second with other seconds, so which one stayed can be told.
func putTwice(t *testing.T, firstPassed, secondPassed bool) (
	evidence.Record, string,
) {
	t.Helper()
	store, repo := open(t)
	first := record(pkgA, sumOne, at(10))
	first.Passed = firstPassed
	second := record(pkgA, sumOne, at(20))
	second.Passed, second.Seconds = secondPassed, 99
	for _, rec := range []evidence.Record{first, second} {
		if err := store.Put(rec); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := store.Get(pkgA, sumOne)
	if !ok || err != nil {
		t.Fatalf("get: ok %v, err %v", ok, err)
	}
	return got, filepath.Dir(filed(repo, pkgA, sumOne))
}

func TestPutPassThenFailFilesTheFailure(t *testing.T) {
	t.Parallel()
	got, dir := putTwice(t, true, false)
	if got.Passed || got.Seconds != 99 {
		t.Errorf("a failure did not replace a pass: %+v", got)
	}
	if left, _ := os.ReadDir(dir); len(left) != count.One {
		t.Errorf("%d files beside the record", len(left))
	}
}

func TestAntiPutFailThenPassKeepsTheFailure(t *testing.T) {
	t.Parallel()
	got, dir := putTwice(t, false, true)
	if got.Passed || got.Seconds != 1.5 {
		t.Errorf("a pass replaced a failure: %+v", got)
	}
	if left, _ := os.ReadDir(dir); len(left) != count.One {
		t.Errorf("%d files beside the record", len(left))
	}
}

func TestPutFailThenFailKeepsTheFirstFailure(t *testing.T) {
	t.Parallel()
	got, _ := putTwice(t, false, false)
	if got.Passed || got.Seconds != 1.5 {
		t.Errorf("a failure replaced a failure: %+v", got)
	}
}

func TestAntiPutPassThenPassKeepsTheFirstPass(t *testing.T) {
	t.Parallel()
	got, _ := putTwice(t, true, true)
	if !got.Passed || got.Seconds != 1.5 {
		t.Errorf("a pass replaced a pass: %+v", got)
	}
}
