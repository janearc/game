package evidence_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// what Keep files, Fetch gives back, Kept names, and the folder is
// marked out of git.
func TestKeepThenFetchAndKept(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	for _, sum := range []string{sumTwo, sumOne} {
		err := store.Keep("coverage", pkgA, sum, []byte(sum))
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Fetch("coverage", pkgA, sumOne)
	if err != nil || string(got) != sumOne {
		t.Errorf("fetch: %q, %v", got, err)
	}
	sums, err := store.Kept("coverage", pkgA)
	if err != nil || !slices.Equal(sums, []string{sumOne, sumTwo}) {
		t.Errorf("kept: %v, %v", sums, err)
	}
	mark := filepath.Join(repo, ".game5", "testing", "coverage",
		".gitignore")
	if text, err := os.ReadFile(mark); err != nil || string(text) != "*\n" {
		t.Errorf("the folder's .gitignore: %q, %v", text, err)
	}
}

func TestAntiKeepReplacesWhatWasFiled(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	for _, text := range []string{"first", "second"} {
		if err := store.Keep("ast", pkgA, sumOne,
			[]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Fetch("ast", pkgA, sumOne)
	if err != nil || string(got) != "second" {
		t.Errorf("fetch after two keeps: %q, %v", got, err)
	}
}

// a sum not kept is fs.ErrNotExist, and a package with none has no sums.
func TestNothingKeptIsAbsent(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	_, err := store.Fetch("ast", pkgA, sumOne)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("fetch of nothing: %v", err)
	}
	sums, err := store.Kept("ast", pkgA)
	if err != nil || sums != nil {
		t.Errorf("kept of nothing: %v, %v", sums, err)
	}
}

// a file in the folder not named for a sum is passed over.
func TestKeptPassesOverOtherFiles(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := store.Keep("ast", pkgA, sumOne, nil); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, ".game5", "testing", "ast", pkgA)
	for _, name := range []string{"notes.json", "x.txt"} {
		err := os.WriteFile(filepath.Join(dir, name), nil, 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}
	sums, err := store.Kept("ast", pkgA)
	if err != nil || !slices.Equal(sums, []string{sumOne}) {
		t.Errorf("kept: %v, %v", sums, err)
	}
}

// results is Put's, and a folder it does not know, a path that is not
// an import path and a word that is not a sum are refused.
func TestKeepRefusesWhatItDoesNotFile(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	for _, refused := range []struct{ folder, pkg, sum string }{
		{"results", pkgA, sumOne},
		{"../x", pkgA, sumOne},
		{"ast", "../a", sumOne},
		{"ast", pkgA, "not-a-sum"},
	} {
		err := store.Keep(refused.folder, refused.pkg, refused.sum, nil)
		if err == nil {
			t.Errorf("keep %v was not refused", refused)
		}
		_, err = store.Fetch(refused.folder, refused.pkg, refused.sum)
		if err == nil {
			t.Errorf("fetch %v was not refused", refused)
		}
	}
	if _, err := store.Kept("results", pkgA); err == nil {
		t.Error("kept of results was not refused")
	}
	if _, err := os.Stat(filepath.Join(repo, ".game5")); err == nil {
		t.Error("a refused keep made the store")
	}
}

func TestAntiKeepTakesEachKeptFolder(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	for _, folder := range []string{"coverage", "ast"} {
		if err := store.Keep(folder, pkgA, sumOne, nil); err != nil {
			t.Errorf("%s: %v", folder, err)
		}
	}
}

// a folder where the file would go is an error, and is left.
func TestKeepOverAFolderIsAnError(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	where := filepath.Join(repo, ".game5", "testing", "ast", pkgA,
		sumOne+".json", "inside")
	if err := os.MkdirAll(where, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := store.Keep("ast", pkgA, sumOne, nil); err == nil {
		t.Error("keep over a folder succeeded")
	}
	if _, err := os.Stat(where); err != nil {
		t.Errorf("the folder was not left: %v", err)
	}
}

// a link out of the project is not written through by Keep.
func TestKeepDoesNotWriteThroughALinkOut(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".game5"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := os.Symlink(outside, filepath.Join(repo, ".game5", "testing"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Keep("ast", pkgA, sumOne, nil); err == nil {
		t.Error("keep through a link out of the project succeeded")
	}
	if _, err := store.Kept("ast", pkgA); err == nil {
		t.Error("kept read through a link out of the project")
	}
}

// the store's root is the repository it was opened on.
func TestRootIsTheRepository(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if err := os.WriteFile(filepath.Join(repo, "x"), []byte("y"),
		0o644); err != nil {
		t.Fatal(err)
	}
	got, err := store.Root().ReadFile("x")
	if err != nil || string(got) != "y" {
		t.Errorf("read through the root: %q, %v", got, err)
	}
}
