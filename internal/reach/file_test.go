package reach_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/reach"
)

// sums of the length keys make.
var (
	sumOne = strings.Repeat("a1", 32)
	sumTwo = strings.Repeat("b2", 32)
)

// opened is a store on a fresh repository, closed with the test.
func opened(t *testing.T) (*evidence.Store, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := evidence.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store, dir
}

// collection is a collection of the evidence package at a sum and time.
func collection(sum string, seconds int64) (reach.Coverage, reach.Source) {
	cov := evidenceCoverage()
	cov.Sum, cov.When = sum, time.Unix(seconds, 0).UTC()
	src := evidenceSource()
	src.Key.Sum = sum
	return cov, src
}

// filing files a collection, failing the test when it cannot.
func filing(t *testing.T, store *evidence.Store, sum string,
	seconds int64) {
	t.Helper()
	cov, src := collection(sum, seconds)
	if err := reach.File(store, cov, src); err != nil {
		t.Fatal(err)
	}
}

// the newest collection is given back as it was filed, whatever order
// it was filed in.
func TestNewestIsTheLatestFiled(t *testing.T) {
	t.Parallel()
	for _, order := range [][]string{{sumOne, sumTwo}, {sumTwo, sumOne}} {
		store, _ := opened(t)
		for _, sum := range order {
			seconds := int64(100)
			if sum == sumTwo {
				seconds = 200
			}
			filing(t, store, sum, seconds)
		}
		cov, src, ok, err := reach.Newest(store, "example.com/m/a")
		if err != nil || !ok || cov.Sum != sumTwo ||
			src.Key.Sum != sumTwo {
			t.Errorf("order %v: %s, %v, %v", order, cov.Sum, ok, err)
		}
		if len(cov.Tests) != len(evidenceCoverage().Tests) ||
			src.Hashes.Functions["a/a.go:F"] != "f1" {
			t.Errorf("the collection did not come back whole")
		}
	}
}

// a coverage without its source beside it is not evidence.
func TestACoverageWithoutItsSourceIsNone(t *testing.T) {
	t.Parallel()
	store, dir := opened(t)
	filing(t, store, sumOne, 100)
	err := os.Remove(filepath.Join(dir, ".game5", "testing", "ast",
		"example.com/m/a", sumOne+".json"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, ok, err := reach.Newest(store, "example.com/m/a")
	if ok || err != nil {
		t.Errorf("found %v, %v", ok, err)
	}
}

// a filed record that does not read is an error.
func TestAFileThatDoesNotReadIsAnError(t *testing.T) {
	t.Parallel()
	for _, folder := range []string{"coverage", "ast"} {
		store, dir := opened(t)
		filing(t, store, sumOne, 100)
		err := os.WriteFile(filepath.Join(dir, ".game5", "testing",
			folder, "example.com/m/a", sumOne+".json"), []byte("{"),
			0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _, ok, err := reach.Newest(store, "example.com/m/a")
		if ok || err == nil || !strings.Contains(err.Error(), folder) {
			t.Errorf("%s: %v, %v", folder, ok, err)
		}
	}
}

// a store that cannot be read or written is an error.
func TestAStoreThatCannotBeUsedIsAnError(t *testing.T) {
	t.Parallel()
	store, dir := opened(t)
	if err := os.MkdirAll(filepath.Join(dir, ".game5"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := os.Symlink(t.TempDir(), filepath.Join(dir, ".game5", "testing"))
	if err != nil {
		t.Fatal(err)
	}
	cov, src := collection(sumOne, 100)
	if err := reach.File(store, cov, src); err == nil {
		t.Error("filed through a link out of the project")
	}
	if _, _, _, err := reach.Newest(store, "example.com/m/a"); err == nil {
		t.Error("read through a link out of the project")
	}
}
