package evidence_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
)

// sampled is a sample's mutation result for a package and sum, that
// ran so many mutants, ended at a time.
func sampled(pkg, sum string, run int, when time.Time) evidence.Mutation {
	return evidence.Mutation{
		Package: pkg, Sum: sum, Score: 99.6, Low: 98.8, High: 99.8,
		Run: run, Total: 3333, Survivors: 2, Stopped: "interval",
		Sampled: true, Seed: 7, When: when,
	}
}

// mutationFiled is the path of a mutation result's file in a repository.
func mutationFiled(repo, pkg, sum string) string {
	return filepath.Join(repo, resultsDir, filepath.FromSlash(pkg),
		sum+".mutation.json")
}

// sameMutation is whether two results are equal, times by instant.
func sameMutation(one, other evidence.Mutation) bool {
	when := one.When.Equal(other.When)
	one.When, other.When = time.Time{}, time.Time{}
	return when && one == other
}

// damageMutation writes bytes where a mutation result would be filed.
func damageMutation(t *testing.T, repo, pkg, sum, text string) string {
	t.Helper()
	where := mutationFiled(repo, pkg, sum)
	if err := os.MkdirAll(filepath.Dir(where), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(where, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return where
}

func TestPutMutationThenGetIt(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	want := sampled(pkgA, sumOne, 212, at(10))
	if err := store.PutMutation(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.GetMutation(pkgA, sumOne)
	if !ok || err != nil || !sameMutation(got, want) {
		t.Errorf("got %+v, ok %v, err %v; put %+v", got, ok, err, want)
	}
	if _, err := os.Stat(mutationFiled(repo, pkgA, sumOne)); err != nil {
		t.Errorf("the result is not beside the record: %v", err)
	}
	ignore := filepath.Join(repo, resultsDir, ".gitignore")
	if _, err := os.Stat(ignore); err != nil {
		t.Errorf("results is not marked out of git: %v", err)
	}
}

func TestAntiGetMutationOfAnotherSumIsAbsent(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if err := store.PutMutation(sampled(pkgA, sumOne, 1, at(1))); err != nil {
		t.Fatal(err)
	}
	_, ok, err := store.GetMutation(pkgA, sumTwo)
	if ok || err != nil {
		t.Errorf("another sum: ok %v, err %v", ok, err)
	}
	// a test record under the same sum is not a mutation result
	if err := store.Put(record(pkgA, sumTwo, at(1))); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.GetMutation(pkgA, sumTwo); ok || err != nil {
		t.Errorf("a record read as a result: ok %v, err %v", ok, err)
	}
}

func TestAMutationRunOfMoreReplacesTheFirst(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	first := sampled(pkgA, sumOne, 100, at(1))
	more := sampled(pkgA, sumOne, 101, at(2))
	more.Score = 50
	for _, made := range []evidence.Mutation{first, more} {
		if err := store.PutMutation(made); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := store.GetMutation(pkgA, sumOne)
	if !ok || err != nil || !sameMutation(got, more) {
		t.Errorf("got %+v, ok %v, err %v", got, ok, err)
	}
}

func TestAntiAMutationRunOfNoMoreLeavesTheFirst(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	first := sampled(pkgA, sumOne, 100, at(1))
	for _, run := range []int{100, 99} {
		later := sampled(pkgA, sumOne, run, at(2))
		later.Score = 50
		if err := store.PutMutation(first); err != nil {
			t.Fatal(err)
		}
		if err := store.PutMutation(later); err != nil {
			t.Fatal(err)
		}
		got, _, _ := store.GetMutation(pkgA, sumOne)
		if !sameMutation(got, first) {
			t.Errorf("a run of %d replaced one of 100: %+v", run, got)
		}
	}
}

func TestADamagedMutationIsAbsentWithAWarning(t *testing.T) {
	t.Parallel()
	other := `{"Package": "` + pkgA + `", "Sum": "` + sumTwo +
		`", "Stopped": "every"}`
	unknown := `{"Package": "` + pkgA + `", "Sum": "` + sumOne +
		`", "Stopped": "bored"}`
	for _, text := range []string{"", "{", `{"Run": "x"}`, other,
		unknown} {
		store, repo := open(t)
		damageMutation(t, repo, pkgA, sumOne, text)
		_, ok, err := store.GetMutation(pkgA, sumOne)
		if ok || !evidence.IsWarning(err) {
			t.Errorf("%q: ok %v, err %v", text, ok, err)
		}
	}
}

func TestAntiAGoodMutationFileIsAResult(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	good := `{"Package": "` + pkgA + `", "Sum": "` + sumOne +
		`", "Stopped": "every", "Score": 99.4}`
	damageMutation(t, repo, pkgA, sumOne, good)
	got, ok, err := store.GetMutation(pkgA, sumOne)
	if !ok || err != nil || got.Score != 99.4 {
		t.Errorf("got %+v, ok %v, err %v", got, ok, err)
	}
}

func TestPutMutationReplacesADamagedFile(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	damageMutation(t, repo, pkgA, sumOne, "{")
	want := sampled(pkgA, sumOne, count.One, at(3))
	if err := store.PutMutation(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.GetMutation(pkgA, sumOne)
	if !ok || err != nil || !sameMutation(got, want) {
		t.Errorf("not healed: ok %v, err %v", ok, err)
	}
}

func TestPutMutationRefusesWhatItCannotFile(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	bored := sampled(pkgA, sumOne, count.One, at(1))
	bored.Stopped = "bored"
	for _, made := range []evidence.Mutation{
		bored,
		sampled(".", sumOne, count.One, at(1)),
		sampled(pkgA, "not a sum", count.One, at(1)),
	} {
		if err := store.PutMutation(made); err == nil {
			t.Errorf("filed %+v", made)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".game5")); err == nil {
		t.Error("a refused result made the store")
	}
	if _, _, err := store.GetMutation(".", sumOne); err == nil {
		t.Error("got a result of no import path")
	}
	if _, _, err := store.LatestMutation("."); err == nil {
		t.Error("the latest result of no import path")
	}
}

func TestAMutationFileThatCannotBeReadIsAFailure(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	where := damageMutation(t, repo, pkgA, sumOne, "{")
	if err := os.Chmod(where, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(where, 0o644) })
	_, ok, err := store.GetMutation(pkgA, sumOne)
	if ok || err == nil || evidence.IsWarning(err) {
		t.Errorf("ok %v, err %v", ok, err)
	}
	err = store.PutMutation(sampled(pkgA, sumOne, count.One, at(1)))
	if err == nil {
		t.Error("put went on past a file it could not read")
	}
	_, ok, err = store.LatestMutation(pkgA)
	if ok || err == nil || evidence.IsWarning(err) {
		t.Errorf("latest: ok %v, err %v", ok, err)
	}
}

func TestAMutationFileUnderAFolderThatCannotBeListedIsAFailure(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	where := damageMutation(t, repo, pkgA, sumOne, "{")
	dir := filepath.Dir(where)
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if _, ok, err := store.LatestMutation(pkgA); ok || err == nil {
		t.Errorf("latest: ok %v, err %v", ok, err)
	}
}

func TestLatestPassesOverAMutationResult(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Fatal(err)
	}
	if err := store.PutMutation(sampled(pkgA, sumTwo, 1, at(9))); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Latest(pkgA)
	if !ok || err != nil || got.Key.Sum != sumOne {
		t.Errorf("latest: sum %.4s, ok %v, err %v", got.Key.Sum, ok, err)
	}
}

func TestAntiLatestStillWarnsOfAnotherDottedName(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Put(record(pkgA, sumOne, at(1))); err != nil {
		t.Fatal(err)
	}
	damage(t, repo, pkgA, sumTwo+".other", "{}")
	_, ok, err := store.Latest(pkgA)
	if !ok || !evidence.IsWarning(err) {
		t.Errorf("ok %v, err %v", ok, err)
	}
}

func TestLatestMutationIsTheNewest(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	for _, made := range []evidence.Mutation{
		sampled(pkgA, sumOne, 1, at(5)),
		sampled(pkgA, sumTwo, 1, at(9)),
		sampled(pkgA, sumTre, 1, at(2)),
	} {
		if err := store.PutMutation(made); err != nil {
			t.Fatal(err)
		}
	}
	// a record, a damaged result and a stray file beside them
	if err := store.Put(record(pkgA, sumOne, at(99))); err != nil {
		t.Fatal(err)
	}
	damageMutation(t, repo, pkgA, strings.Repeat("d4", 32), "{")
	damageMutation(t, repo, pkgA, "notes", "{")
	got, ok, err := store.LatestMutation(pkgA)
	if !ok || got.Sum != sumTwo {
		t.Errorf("latest: sum %.4s, ok %v", got.Sum, ok)
	}
	var warning evidence.Warning
	if !errors.As(err, &warning) ||
		!strings.HasSuffix(warning.Path(), "d4.mutation.json") {
		t.Errorf("the damaged result is not named: %v", err)
	}
}

func TestAntiLatestMutationOfEqualTimesIsTheLargerSum(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	for _, sum := range []string{sumTwo, sumOne} {
		if err := store.PutMutation(sampled(pkgA, sum, 1, at(5))); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := store.LatestMutation(pkgA)
	if !ok || err != nil || got.Sum != sumTwo {
		t.Errorf("latest: sum %.4s, ok %v, err %v", got.Sum, ok, err)
	}
}

func TestLatestMutationOfNothingIsAbsent(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if _, ok, err := store.LatestMutation(pkgA); ok || err != nil {
		t.Errorf("an empty store: ok %v, err %v", ok, err)
	}
	entries, _ := os.ReadDir(repo)
	if len(entries) != count.Nothing {
		t.Errorf("latest made %d entries", len(entries))
	}
}

// drawnMutation is a mutation result for a package, a sum drawn.
func drawnMutation(t *rapid.T, pkg string) evidence.Mutation {
	return evidence.Mutation{
		Package: pkg, Sum: drawnSum.Draw(t, "sum"),
		Score:     rapid.Float64Range(0, 100).Draw(t, "score"),
		Low:       rapid.Float64Range(0, 100).Draw(t, "low"),
		High:      rapid.Float64Range(0, 100).Draw(t, "high"),
		Run:       rapid.IntRange(0, 5000).Draw(t, "run"),
		Total:     rapid.IntRange(0, 5000).Draw(t, "total"),
		Survivors: rapid.IntRange(0, 5000).Draw(t, "survivors"),
		Stopped: rapid.SampledFrom([]string{"every", "interval",
			"spent"}).Draw(t, "stopped"),
		Sampled: rapid.Bool().Draw(t, "sampled"),
		Seed:    rapid.Uint64().Draw(t, "seed"),
		When: time.Unix(rapid.Int64Range(0, 4e9).Draw(t, "when"),
			rapid.Int64Range(0, 999999999).Draw(t, "nanos")),
	}
}

// any result filed is read back as it was, and of two under one key the
// one that ran more is kept, the first when they ran as many.
func TestMutationPutGetProperty(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		store, done := openDrawn(t)
		defer done()
		pkg := drawnPackage.Draw(t, "package")
		first := drawnMutation(t, pkg)
		second := drawnMutation(t, pkg)
		second.Sum = first.Sum
		for _, made := range []evidence.Mutation{first, second} {
			if err := store.PutMutation(made); err != nil {
				t.Fatal(err)
			}
		}
		want := first
		if second.Run > first.Run {
			want = second
		}
		got, ok, err := store.GetMutation(pkg, first.Sum)
		if !ok || err != nil || !sameMutation(got, want) {
			t.Fatalf("got %+v, ok %v, err %v; want %+v", got, ok, err,
				want)
		}
	})
}

func TestAMutationThatCannotBeWrittenIsAnError(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	bad := sampled(pkgA, sumOne, count.One, at(1))
	bad.Score = nan()
	if err := store.PutMutation(bad); err == nil {
		t.Error("a result json cannot hold was put")
	}
	other, repo := open(t)
	kept := filepath.Join(repo, ".game5", "testing")
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(kept, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(kept, 0o755) })
	err := other.PutMutation(sampled(pkgA, sumOne, count.One, at(1)))
	if err == nil {
		t.Error("put where the store cannot be made")
	}
}
