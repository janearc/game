package evidence_test

import (
	"os"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
)

// drawnSum is a sum, as keys makes them: sixty-four hex digits.
var drawnSum = rapid.StringMatching(`[0-9a-f]{64}`)

// drawnPackage is an import path of one to three folders.
var drawnPackage = rapid.StringMatching(`[a-z][a-z0-9.-]{0,7}(/[a-z][a-z0-9]{0,7}){0,2}`)

// drawnInputs is inputs sorted as keys sorts them, none alike.
func drawnInputs(t *rapid.T) []keys.Input {
	kinds := rapid.IntRange(int(keys.GoVersion), int(keys.Environ))
	made := rapid.SliceOfNDistinct(
		rapid.Custom(func(t *rapid.T) keys.Input {
			return keys.Input{
				Kind:   keys.Kind(kinds.Draw(t, "kind")),
				Name:   rapid.StringMatching(`[a-zA-Z0-9_./-]{1,12}`).Draw(t, "name"),
				Digest: drawnSum.Draw(t, "digest"),
			}
		}),
		count.Nothing, 6,
		func(in keys.Input) string { return in.String() },
	).Draw(t, "inputs")
	slices.SortFunc(made, func(a, b keys.Input) int {
		if a.Kind != b.Kind {
			return int(a.Kind) - int(b.Kind)
		}
		return stringCompare(a.Name, b.Name)
	})
	return made
}

// stringCompare orders two strings.
func stringCompare(a, b string) int {
	switch {
	case a < b:
		return -count.One
	case a > b:
		return count.One
	}
	return count.Nothing
}

// drawnRecord is a record for a package, a sum drawn.
func drawnRecord(t *rapid.T, pkg string) evidence.Record {
	return evidence.Record{
		Key: keys.Key{
			Package: pkg, Sum: drawnSum.Draw(t, "sum"),
			Inputs: drawnInputs(t),
		},
		Passed:   rapid.Bool().Draw(t, "passed"),
		Seconds:  rapid.Float64Range(0, 1e5).Draw(t, "seconds"),
		Coverage: rapid.Float64Range(-1, 100).Draw(t, "coverage"),
		Go:       rapid.StringMatching(`go1\.[0-9]{2}\.[0-9]`).Draw(t, "go"),
		When: time.Unix(rapid.Int64Range(0, 4e9).Draw(t, "when"),
			rapid.Int64Range(0, 999999999).Draw(t, "nanos")),
	}
}

// openDrawn is a store on a fresh repository, for one drawn case; the
// returned function closes it and removes the repository.
func openDrawn(t *rapid.T) (*evidence.Store, func()) {
	repo, err := os.MkdirTemp("", "evidence-prop-")
	if err != nil {
		t.Fatal(err)
	}
	store, err := evidence.Open(repo)
	if err != nil {
		os.RemoveAll(repo)
		t.Fatal(err)
	}
	return store, func() {
		store.Close()
		os.RemoveAll(repo)
	}
}

func TestPropAnyRecordPutIsGotBackEqual(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		store, done := openDrawn(t)
		defer done()
		want := drawnRecord(t, drawnPackage.Draw(t, "package"))
		if err := store.Put(want); err != nil {
			t.Fatal(err)
		}
		got, ok, err := store.Get(want.Key.Package, want.Key.Sum)
		if err != nil || !ok || !same(got, want) {
			t.Fatalf("put %+v, got %+v (ok %v, err %v)",
				want, got, ok, err)
		}
	})
}

func TestPropAntiAnotherSumIsNeverGot(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		store, done := openDrawn(t)
		defer done()
		want := drawnRecord(t, drawnPackage.Draw(t, "package"))
		if err := store.Put(want); err != nil {
			t.Fatal(err)
		}
		other := drawnSum.Filter(func(sum string) bool {
			return sum != want.Key.Sum
		}).Draw(t, "other")
		if _, ok, _ := store.Get(want.Key.Package, other); ok {
			t.Fatalf("got a record for a sum never put")
		}
	})
}

// distinct is records for one package under distinct sums.
func distinct(t *rapid.T, pkg string) []evidence.Record {
	return rapid.SliceOfNDistinct(
		rapid.Custom(func(t *rapid.T) evidence.Record {
			return drawnRecord(t, pkg)
		}),
		count.One, 5,
		func(rec evidence.Record) string { return rec.Key.Sum },
	).Draw(t, "records")
}

func TestPropPutOrderDoesNotChangeWhatGetGives(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		pkg := drawnPackage.Draw(t, "package")
		recs := distinct(t, pkg)
		shuffled := rapid.Permutation(recs).Draw(t, "order")
		one, doneOne := openDrawn(t)
		defer doneOne()
		two, doneTwo := openDrawn(t)
		defer doneTwo()
		for i := range recs {
			if err := one.Put(recs[i]); err != nil {
				t.Fatal(err)
			}
			if err := two.Put(shuffled[i]); err != nil {
				t.Fatal(err)
			}
		}
		for _, rec := range recs {
			a, _, _ := one.Get(pkg, rec.Key.Sum)
			b, _, _ := two.Get(pkg, rec.Key.Sum)
			if !same(a, b) || !same(a, rec) {
				t.Fatalf("order changed %.8s", rec.Key.Sum)
			}
		}
		a, _, _ := one.Latest(pkg)
		b, _, _ := two.Latest(pkg)
		if !same(a, b) {
			t.Fatalf("order changed latest")
		}
	})
}

func TestPropAntiPutOrderOfOneKeyDoesChangeIt(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		pkg := drawnPackage.Draw(t, "package")
		first := drawnRecord(t, pkg)
		first.Passed = true
		second := first
		second.Seconds = first.Seconds + 1
		one, doneOne := openDrawn(t)
		defer doneOne()
		two, doneTwo := openDrawn(t)
		defer doneTwo()
		one.Put(first)
		one.Put(second)
		two.Put(second)
		two.Put(first)
		a, _, _ := one.Get(pkg, first.Key.Sum)
		b, _, _ := two.Get(pkg, first.Key.Sum)
		if a.Seconds == b.Seconds {
			t.Fatal("the later put of a pass edited the first")
		}
	})
}

func TestPropAKeyThatEverSawAFailureReadsAsFailed(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		pkg := drawnPackage.Draw(t, "package")
		base := drawnRecord(t, pkg)
		passes := rapid.SliceOfN(rapid.Bool(), count.One, 8).
			Draw(t, "outcomes")
		store, done := openDrawn(t)
		defer done()
		failed := false
		for i, passed := range passes {
			rec := base
			rec.Passed = passed
			rec.Seconds = float64(i)
			failed = failed || !passed
			if err := store.Put(rec); err != nil {
				t.Fatal(err)
			}
			got, _, _ := store.Get(pkg, base.Key.Sum)
			if got.Passed == failed {
				t.Fatalf("after put %d: failure seen %v, passed %v",
					i, failed, got.Passed)
			}
		}
	})
}

func TestPropAntiAKeyThatNeverSawAFailureReadsAsPassed(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		pkg := drawnPackage.Draw(t, "package")
		base := drawnRecord(t, pkg)
		base.Passed = true
		store, done := openDrawn(t)
		defer done()
		for i := range rapid.IntRange(count.One, 5).Draw(t, "puts") {
			base.Seconds = float64(i)
			if err := store.Put(base); err != nil {
				t.Fatal(err)
			}
		}
		got, _, _ := store.Get(pkg, base.Key.Sum)
		if !got.Passed {
			t.Fatal("a key of passes reads as failed")
		}
	})
}
