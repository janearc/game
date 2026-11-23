package evidence_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/evidence"
)

// says is what a Warning says, or the error's text if it is not one.
func says(err error) string {
	var warning evidence.Warning
	if errors.As(err, &warning) {
		return warning.Says()
	}
	return fmt.Sprint(err)
}

// opOf is the operation of the file error an error is, or none.
func opOf(err error) string {
	var failed *fs.PathError
	if errors.As(err, &failed) {
		return failed.Op
	}
	return ""
}

// lock makes a folder unwritable until the test ends.
func lock(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

// lockedStore is a store whose package folder exists and may be
// written to, but whose folder of testing may not: the .gitignore it
// needs cannot be made, and the file it files could be.
func lockedStore(t *testing.T, folder string) (*evidence.Store, string) {
	t.Helper()
	store, repo := open(t)
	if folder == "results" {
		if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
			t.Fatal(err)
		}
	} else if err := store.Keep(folder, pkgA, sumOne, nil); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, ".game5", "testing", folder)
	if err := os.Remove(filepath.Join(dir, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	lock(t, dir)
	return store, repo
}

func TestAGarbledRecordSaysItIsNotARecord(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damage(t, repo, pkgA, sumOne, "{")
	_, _, err := store.Get(pkgA, sumOne)
	if !strings.HasPrefix(says(err), "not a record (") {
		t.Errorf("a garbled record says %q", says(err))
	}
}

func TestAntiARecordOfAnotherKeySaysSo(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damage(t, repo, pkgA, sumOne, `{"Package":"x","Sum":"ab"}`)
	_, _, err := store.Get(pkgA, sumOne)
	if !strings.Contains(says(err), "another key") {
		t.Errorf("a record of another key says %q", says(err))
	}
}

func TestAGarbledMutationSaysItIsNotAResult(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damageMutation(t, repo, pkgA, sumOne, "{")
	_, _, err := store.GetMutation(pkgA, sumOne)
	if !strings.HasPrefix(says(err), "not a mutation result (") {
		t.Errorf("a garbled result says %q", says(err))
	}
}

func TestAntiAMutationOfAnotherStopSaysSo(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damageMutation(t, repo, pkgA, sumOne, `{"Stopped":"later"}`)
	_, _, err := store.GetMutation(pkgA, sumOne)
	if !strings.Contains(says(err), "not why a run stops") {
		t.Errorf("a result of another stop says %q", says(err))
	}
}

func TestARefusedRecordLeavesNoFile(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	bad := record(pkgA, sumOne, at(1))
	bad.Seconds = nan()
	if err := store.Put(bad); err == nil {
		t.Fatal("a record json cannot hold was put")
	}
	if _, err := os.Stat(filed(repo, pkgA, sumOne)); err == nil {
		t.Error("the refused record left a file")
	}
}

func TestARefusedMutationLeavesNoFile(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	bad := sampled(pkgA, sumOne, 5, at(1))
	bad.Score = nan()
	if err := store.PutMutation(bad); err == nil {
		t.Fatal("a result json cannot hold was put")
	}
	if _, err := os.Stat(mutationFiled(repo, pkgA, sumOne)); err == nil {
		t.Error("the refused result left a file")
	}
}

func TestAnAntiRefusedMutationIsFiled(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.PutMutation(sampled(pkgA, sumOne, 5, at(1))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mutationFiled(repo, pkgA, sumOne)); err != nil {
		t.Error(err)
	}
}

func TestNothingIsFiledWhereTheMarkCannotBeMade(t *testing.T) {
	t.Parallel()
	store, repo := lockedStore(t, "results")
	if err := store.Put(record(pkgA, sumTwo, at(2))); err == nil {
		t.Error("put went on where the folder could not be marked")
	}
	if _, err := os.Stat(filed(repo, pkgA, sumTwo)); err == nil {
		t.Error("a record was filed in a folder not marked out of git")
	}
	err := store.PutMutation(sampled(pkgA, sumTwo, 5, at(2)))
	if err == nil {
		t.Error("putmutation went on where the folder could not be marked")
	}
	if _, err := os.Stat(mutationFiled(repo, pkgA, sumTwo)); err == nil {
		t.Error("a result was filed in a folder not marked out of git")
	}
}

func TestNothingIsKeptWhereTheMarkCannotBeMade(t *testing.T) {
	t.Parallel()
	store, _ := lockedStore(t, "ast")
	if err := store.Keep("ast", pkgA, sumTwo, []byte("x")); err == nil {
		t.Error("keep went on where the folder could not be marked")
	}
	if _, err := store.Fetch("ast", pkgA, sumTwo); err == nil {
		t.Error("bytes were kept in a folder not marked out of git")
	}
}

func TestAnAntiLockedFolderIsMarkedAndFiled(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if err := store.Keep("ast", pkgA, sumTwo, []byte("x")); err != nil {
		t.Fatal(err)
	}
}

func TestIgnoreStopsOnAFolderItCannotLookIn(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	// a file stands where the folder of results should be
	testing := filepath.Join(repo, ".game5", "testing")
	if err := os.MkdirAll(testing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(testing, "results"), nil,
		0o644); err != nil {
		t.Fatal(err)
	}
	if op := opOf(store.Ignore("results")); op != "statat" {
		t.Errorf("ignore failed in %q, not in looking at the mark", op)
	}
}

func TestAntiIgnoreOfNothingThereMarksIt(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Ignore("results"); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(repo, resultsDir, ".gitignore")
	if _, err := os.Stat(mark); err != nil {
		t.Error(err)
	}
}

func TestAFolderThatCannotBeMadeIsSaidToBeSo(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Keep("ast", pkgA, sumOne, nil); err != nil {
		t.Fatal(err)
	}
	// a file stands where a folder of the package's path should be
	file := filepath.Join(repo, ".game5", "testing", "ast", "example.org")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	err := store.Keep("ast", "example.org/m/a", sumOne, nil)
	var failed *fs.PathError
	if !errors.As(err, &failed) || strings.Contains(failed.Path, ".tmp-") {
		t.Errorf("keep failed past making the folder: %v", err)
	}
}

func TestWhatIsMadeIsMadeForReadingAndNotForRunning(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Keep("ast", pkgA, sumOne, []byte("x")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, ".game5", "testing", "ast", "example.com",
		"m", "internal", "a")
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm() & 0o007; got != 0o005 {
		t.Errorf("the folder is open to others as %o, not 5", got)
	}
	info, err = os.Stat(filepath.Join(dir, sumOne+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm() & 0o007; got != 0o004 {
		t.Errorf("the file is open to others as %o, not 4", got)
	}
}

// temporary is a temporary name in an error's text.
var temporary = regexp.MustCompile(`\.tmp-[0-9a-f]+[^0-9a-z]`)

func TestATemporaryNameIsHex(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	// a folder stands where the file should go, so the rename fails
	where := filepath.Join(repo, ".game5", "testing", "ast",
		filepath.FromSlash(pkgA), sumOne+".json")
	if err := os.MkdirAll(filepath.Join(where, "in"), 0o755); err != nil {
		t.Fatal(err)
	}
	for range 60 {
		err := store.Keep("ast", pkgA, sumOne, []byte("x"))
		if err == nil {
			t.Fatal("a file was renamed over a folder")
		}
		if !temporary.MatchString(err.Error() + " ") {
			t.Fatalf("the temporary name is not hex: %v", err)
		}
	}
}

func TestAnUnwritableFolderStopsTheWriteAndDoesNotSpin(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Keep("ast", pkgA, sumOne, nil); err != nil {
		t.Fatal(err)
	}
	lock(t, filepath.Join(repo, ".game5", "testing", "ast",
		filepath.FromSlash(pkgA)))
	done := make(chan error, 1)
	go func() { done <- store.Keep("ast", pkgA, sumTwo, nil) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("keep wrote into a folder that cannot be written")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("keep is still trying a folder that cannot be written")
	}
}

func TestANameThatIsNotAKeyIsAnErrorEverywhere(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	// each says what is wrong with the name, and does not go on to
	// fail in looking for it
	_, _, getErr := store.Get("..", sumOne)
	_, _, latestErr := store.Latest("..")
	_, _, getMutationErr := store.GetMutation("..", sumOne)
	_, _, latestMutationErr := store.LatestMutation("..")
	putErr := store.Put(record("..", sumOne, at(1)))
	putMutationErr := store.PutMutation(sampled("..", sumOne, 5, at(1)))
	for name, err := range map[string]error{
		"get": getErr, "latest": latestErr,
		"getmutation": getMutationErr, "latestmutation": latestMutationErr,
		"put": putErr, "putmutation": putMutationErr,
	} {
		if err == nil || !strings.Contains(err.Error(),
			"not an import path") {
			t.Errorf("%s of a bad package: %v", name, err)
		}
	}
	sums, err := store.Kept("results", pkgA)
	if sums != nil || err == nil ||
		!strings.Contains(err.Error(), "not a folder Keep files in") {
		t.Errorf("kept of a folder not kept: %v, %v", sums, err)
	}
	_, err = store.Fetch("results", pkgA, sumOne)
	if err == nil || !strings.Contains(err.Error(),
		"not a folder Keep files in") {
		t.Errorf("fetch of a folder not kept: %v", err)
	}
}

func TestAntiNothingThereIsNotAnError(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if _, ok, err := store.Latest(pkgA); ok || err != nil {
		t.Errorf("latest: %v, %v", ok, err)
	}
	if _, ok, err := store.LatestMutation(pkgA); ok || err != nil {
		t.Errorf("latestmutation: %v, %v", ok, err)
	}
	_, err := store.Fetch("ast", pkgA, sumOne)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("fetch of nothing: %v", err)
	}
}

// sumN is the nth sum, in the order of their names.
func sumN(n int) string { return strings.Repeat(fmt.Sprintf("%02x", n), 32) }

// the order a folder is listed in is the file system's, so each of the
// sums takes its turn at being the newest: one of them is not listed
// first.
func TestTheNewestOfManyIsTheLatestWhereverItIsListed(t *testing.T) {
	t.Parallel()
	const many = 8
	for newest := range many {
		store, _ := open(t)
		for n := range many {
			when := at(1)
			if n == newest {
				when = at(100)
			}
			if err := store.Put(record(pkgA, sumN(n), when)); err != nil {
				t.Fatal(err)
			}
			if err := store.PutMutation(
				sampled(pkgA, sumN(n), 5, when)); err != nil {
				t.Fatal(err)
			}
		}
		got, ok, err := store.Latest(pkgA)
		if !ok || err != nil || got.Key.Sum != sumN(newest) {
			t.Errorf("latest is %q, %v, %v; want %d",
				got.Key.Sum, ok, err, newest)
		}
		made, ok, err := store.LatestMutation(pkgA)
		if !ok || err != nil || made.Sum != sumN(newest) {
			t.Errorf("latestmutation is %q, %v, %v; want %d",
				made.Sum, ok, err, newest)
		}
	}
}

func TestLatestMutationPassesOverWhatIsNotAResultWithoutWarning(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Fatal(err)
	}
	if err := store.PutMutation(sampled(pkgA, sumTwo, 5, at(2))); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(filed(repo, pkgA, sumOne))
	for _, stray := range []string{"zz.mutation.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, stray), nil,
			0o644); err != nil {
			t.Fatal(err)
		}
	}
	made, ok, err := store.LatestMutation(pkgA)
	if !ok || err != nil || made.Sum != sumTwo {
		t.Errorf("latestmutation: %q, %v, %v", made.Sum, ok, err)
	}
}
