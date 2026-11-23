package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/count"
)

// linkedOut is a checkout whose bin is a link to a folder outside it,
// and that folder.
func linkedOut(t *testing.T) (checkout, outside string) {
	t.Helper()
	checkout, outside = t.TempDir(), t.TempDir()
	err := os.Symlink(outside, filepath.Join(checkout, "bin"))
	if err != nil {
		t.Fatal(err)
	}
	return checkout, outside
}

// keptOutside writes the file a check would clear or read, at its place
// in the folder outside, and says where it is.
func keptOutside(t *testing.T, outside, name string) string {
	t.Helper()
	path := filepath.Join(outside, ".cover", name)
	if err := os.MkdirAll(filepath.Dir(path), folderMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(staleProfile), ownerWrites); err != nil {
		t.Fatal(err)
	}
	return path
}

// a checkout whose bin leaves it is refused before the tests run, and
// nothing is made in the folder it points at.
func TestProfileFolderIsNotMadeThroughALinkOutOfTheTree(t *testing.T) {
	t.Parallel()
	checkout, outside := linkedOut(t)
	if err := makeProfileFolder(checkout); err == nil {
		t.Fatal("a bin that leaves the checkout was made into")
	}
	if left, _ := os.ReadDir(outside); len(left) != count.Nothing {
		t.Errorf("a folder was made outside the checkout: %v", left)
	}
}

// a profile outside the checkout, of a name check keeps, is not removed
// when check clears the profiles before a run.
func TestAProfileOutsideTheTreeIsNotCleared(t *testing.T) {
	t.Parallel()
	checkout, outside := linkedOut(t)
	kept := keptOutside(t, outside, "go.out")
	if err := clearProfiles(checkout, nil); err == nil {
		t.Error("profiles were cleared through a link out of the checkout")
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("a file outside the checkout was removed: %v", err)
	}
}

// a profile outside the checkout is not read as a group's, and no
// merged one is written there.
func TestAProfileOutsideTheTreeIsNeitherReadNorMerged(t *testing.T) {
	t.Parallel()
	checkout, outside := linkedOut(t)
	keptOutside(t, outside, "go-plain.out")
	err := mergeInto(checkout, []testGroup{{name: "plain"}})
	if err == nil {
		t.Error("a profile outside the checkout was merged")
	}
	merged := filepath.Join(outside, ".cover", "go.out")
	if _, statErr := os.Stat(merged); statErr == nil {
		t.Error("a merged profile was written outside the checkout")
	}
	if _, err := profileFiles(checkout); err == nil {
		t.Error("a merged profile outside the checkout was read")
	}
}

// the anti-test: a bin that is a link to a folder inside the checkout,
// or an ordinary folder, is made into, cleared, merged and read as ever,
// and the merged profile is the owner's alone.
func TestProfilesInsideTheTreeAreMadeMergedAndKept(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	inside := filepath.Join(checkout, "out")
	if err := os.Mkdir(inside, folderMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("out", filepath.Join(checkout, "bin")); err != nil {
		t.Fatal(err)
	}
	if err := makeProfileFolder(checkout); err != nil {
		t.Fatalf("a bin that stays in the checkout: %v", err)
	}
	group := testGroup{name: "plain"}
	written := filepath.Join(inside, ".cover", "go-plain.out")
	if err := os.WriteFile(written, []byte(staleProfile),
		ownerWrites); err != nil {
		t.Fatal(err)
	}
	if err := mergeInto(checkout, []testGroup{group}); err != nil {
		t.Fatalf("a profile inside the checkout: %v", err)
	}
	if err := clearProfiles(checkout, []testGroup{group}); err != nil {
		t.Fatalf("clearing inside the checkout: %v", err)
	}
	if _, err := os.Stat(written); err == nil {
		t.Error("the group's profile was not cleared")
	}
}

// the merged profile is written for its owner alone.
func TestTheMergedProfileIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	if err := makeProfileFolder(checkout); err != nil {
		t.Fatal(err)
	}
	group := testGroup{name: "plain"}
	err := os.WriteFile(filepath.Join(checkout, group.profile()),
		[]byte(staleProfile), ownerWrites)
	if err != nil {
		t.Fatal(err)
	}
	if err := mergeInto(checkout, []testGroup{group}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(checkout, goProfile))
	if err != nil || info.Mode().Perm() != profileMode {
		t.Errorf("the merged profile is %v, %v", info, err)
	}
}

// trackedFolders is a checkout that holds bin and bin/.cover as real
// folders, as a repository tracking them would, and the folder outside
// it that a link will point to.
func trackedFolders(t *testing.T) (checkout, outside string) {
	t.Helper()
	checkout, outside = t.TempDir(), t.TempDir()
	err := os.MkdirAll(filepath.Join(checkout, goFolder), folderMode)
	if err != nil {
		t.Fatal(err)
	}
	return checkout, outside
}

// a tracked link at bin/.cover/go.html is removed when check clears the
// profiles, so go's report is written into a name that is no link, and
// the file the link pointed at is left as it was.
func TestAReportLinkOutOfTheTreeIsRemovedNotFollowed(t *testing.T) {
	t.Parallel()
	checkout, outside := trackedFolders(t)
	target := filepath.Join(outside, "elsewhere.html")
	if err := os.WriteFile(target, []byte("mine"), ownerWrites); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(checkout, goHTML)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := clearProfiles(checkout, nil); err != nil {
		t.Fatalf("clearing with a link at the report: %v", err)
	}
	if _, err := os.Lstat(link); err == nil {
		t.Error("the link at the report was left")
	}
	kept, err := os.ReadFile(target)
	if err != nil || string(kept) != "mine" {
		t.Errorf("what the link pointed at is %q, %v", kept, err)
	}
}

// the anti-test: an ordinary report from an earlier run is cleared as
// well, so the next one is this run's.
func TestAnOrdinaryReportIsCleared(t *testing.T) {
	t.Parallel()
	checkout, _ := trackedFolders(t)
	report := filepath.Join(checkout, goHTML)
	if err := os.WriteFile(report, []byte("old"), ownerWrites); err != nil {
		t.Fatal(err)
	}
	if err := clearProfiles(checkout, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(report); err == nil {
		t.Error("an old report was left")
	}
}

// an absolute link is refused even when it points back inside the tree;
// a relative link inside the tree, as the anti-test of the profiles
// above makes one, is the way to link bin.
func TestAnAbsoluteLinkInsideTheTreeIsRefused(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	inside := filepath.Join(checkout, "out")
	if err := os.Mkdir(inside, folderMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(inside, filepath.Join(checkout, "bin")); err != nil {
		t.Fatal(err)
	}
	if err := makeProfileFolder(checkout); err == nil {
		t.Error("an absolute link inside the tree was followed")
	}
}
