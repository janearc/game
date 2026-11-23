package evidence

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/keys"
)

// sumRace is a sum for the writes below.
var sumRace = strings.Repeat("d4", 32)

// pkgRace is a package for the writes below.
const pkgRace = "example.com/m/race"

// raced is a store on a fresh repository, closed with the test, and
// where a record of pkgRace and sumRace is filed.
func raced(t *testing.T) (*Store, string, string) {
	t.Helper()
	repo := t.TempDir()
	store, err := Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	where, err := name(pkgRace, sumRace)
	if err != nil {
		t.Fatal(err)
	}
	return store, repo, where
}

// recordOf is the bytes of a record of pkgRace and sumRace.
func recordOf(t *testing.T, passed bool, seconds float64) []byte {
	t.Helper()
	raw, err := encode(Record{Key: keys.Key{Package: pkgRace,
		Sum: sumRace}, Passed: passed, Seconds: seconds,
		When: time.Unix(1, 0).UTC()})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// beside is how many files are in the folder of a record.
func beside(t *testing.T, repo, where string) int {
	t.Helper()
	left, err := os.ReadDir(filepath.Join(repo, path.Dir(where)))
	if err != nil {
		t.Fatal(err)
	}
	return len(left)
}

// a pass created where a failure was filed after the look leaves the
// failure as it is, and nothing is left beside it.
func TestCreateLeavesAFileThatIsThere(t *testing.T) {
	t.Parallel()
	store, repo, where := raced(t)
	failure := recordOf(t, false, 7)
	if err := store.write(where, failure); err != nil {
		t.Fatal(err)
	}
	if err := store.create(where, recordOf(t, true, 1)); err != nil {
		t.Fatalf("create over a file: %v", err)
	}
	got, ok, err := store.Get(pkgRace, sumRace)
	if err != nil || !ok || got.Passed || got.Seconds != 7 {
		t.Errorf("the failure was replaced: %+v, ok %v, err %v", got, ok,
			err)
	}
	if left := beside(t, repo, where); left != 1 {
		t.Errorf("%d files in the folder", left)
	}
}

// the anti-test: where there is no file, create writes the record
// whole, and write replaces one that is there.
func TestAntiCreateWritesWhereNoFileIsAndWriteReplaces(t *testing.T) {
	t.Parallel()
	store, repo, where := raced(t)
	if err := store.create(where, recordOf(t, true, 1)); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Get(pkgRace, sumRace)
	if err != nil || !ok || !got.Passed || got.Seconds != 1 {
		t.Fatalf("not created: %+v, ok %v, err %v", got, ok, err)
	}
	if left := beside(t, repo, where); left != 1 {
		t.Errorf("%d files in the folder", left)
	}
	if err := store.write(where, recordOf(t, false, 7)); err != nil {
		t.Fatal(err)
	}
	got, _, _ = store.Get(pkgRace, sumRace)
	if got.Passed || got.Seconds != 7 {
		t.Errorf("write did not replace: %+v", got)
	}
}

// a link that fails for another reason than a file being there is an
// error, and the temporary file is not left.
func TestCreateSaysWhyItCouldNotLink(t *testing.T) {
	t.Parallel()
	store, repo, where := raced(t)
	long := path.Join(path.Dir(where), strings.Repeat("x", 300))
	if err := store.create(long, []byte("{}")); err == nil {
		t.Error("a name too long was linked")
	}
	if left := beside(t, repo, where); left != 0 {
		t.Errorf("%d files left in the folder", left)
	}
}

// a pass placed where a failure was filed after the look leaves the
// failure; a failure placed there replaces it, and a pass over a file
// that could not be read replaces that.
func TestPlaceByWhatIsFiled(t *testing.T) {
	t.Parallel()
	store, _, where := raced(t)
	if err := store.write(where, recordOf(t, false, 7)); err != nil {
		t.Fatal(err)
	}
	pass := recordOf(t, true, 1)
	if err := store.place(where, pass, true, false); err != nil {
		t.Fatal(err)
	}
	got, _, _ := store.Get(pkgRace, sumRace)
	if got.Passed || got.Seconds != 7 {
		t.Errorf("a pass replaced a failure: %+v", got)
	}
	if err := store.place(where, pass, true, true); err != nil {
		t.Fatal(err)
	}
	got, _, _ = store.Get(pkgRace, sumRace)
	if !got.Passed || got.Seconds != 1 {
		t.Errorf("a pass did not replace a damaged file: %+v", got)
	}
	if err := store.place(where, recordOf(t, false, 9), false,
		false); err != nil {
		t.Fatal(err)
	}
	got, _, _ = store.Get(pkgRace, sumRace)
	if got.Passed || got.Seconds != 9 {
		t.Errorf("a failure did not replace a pass: %+v", got)
	}
}

// an error before any temporary file is made is said as it is, with no
// removal of a file that was never made joined to it.
func TestAnErrorBeforeAnyFileIsSaidAlone(t *testing.T) {
	t.Parallel()
	store, repo, where := raced(t)
	file := filepath.Join(repo, path.Dir(path.Dir(where)))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, put := range []func(string, []byte) error{store.write,
		store.create} {
		err := put(where, []byte("{}"))
		if err == nil || strings.Contains(err.Error(), "remove") {
			t.Errorf("a folder that is a file: %v", err)
		}
	}
}
