package mutants

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
)

// resolved is a new directory with its links resolved, as Run resolves
// its root.
func resolved(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// goEnv is the environment a run gives its go commands, in a world of the
// test's own: a home and a cache that are its own, telemetry off so that
// go leaves nothing writing there, and no workspace. the world goes with
// the test.
func goEnv(t *testing.T) []string {
	t.Helper()
	caller := os.Environ()
	where, err := contain.Locate(caller)
	if err != nil {
		t.Fatal(err)
	}
	world, err := contain.Make(contain.Disk(), t.TempDir(), caller, where)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = world.Remove() })
	return world.Env(world.Tmp())
}

// unreadableFile writes a file its owner cannot read, and opens it again
// when the test is done so its folder can be removed. root reads
// anything, so a test that needs one is skipped there.
func unreadableFile(t *testing.T, root, rel string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	put(t, root, rel, "kept from you\n")
	path := filepath.Join(root, rel)
	if err := os.Chmod(path, count.Nothing); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, ownerWrites) })
}

// within is the directory itself and what is under it, and nothing that
// only begins with its name.
func TestWithinIsTheDirectoryAndUnderIt(t *testing.T) {
	t.Parallel()
	for _, each := range []struct {
		dir, path string
		want      bool
	}{
		{"/a", "/a", true},
		{"/a", "/a/b", true},
		{"/a", "/ab", false},
		{"/a", "/", false},
		{"/a/b", "/a", false},
		{"/a", "/a/..b", true},
		{"/", "/x", true},
	} {
		if got := within(each.dir, each.path); got != each.want {
			t.Errorf("within(%s, %s) = %v", each.dir, each.path, got)
		}
	}
}

// besideFixture is a tree whose two modules replace modules with
// directories outside it, inside it, by absolute path and by version.
func besideFixture(t *testing.T) string {
	t.Helper()
	parent := resolved(t)
	put(t, parent, "tree/go.mod", "module m\n\ngo 1.27\n\n"+
		"replace example.com/a => ../sib\n\n"+
		"replace example.com/b => ./inner\n\n"+
		"replace example.com/c => /elsewhere/c\n\n"+
		"replace example.com/d => example.com/e v1.0.0\n")
	put(t, parent, "tree/sub/go.mod", "module m/sub\n\ngo 1.27\n\n"+
		"replace example.com/a => ../../sib\n\n"+
		"replace example.com/f => ../../other\n\n"+
		"replace example.com/g => ../\n")
	put(t, parent, "sib/s.txt", "sibling\n")
	put(t, parent, "other/o.txt", "other\n")
	return filepath.Join(parent, "tree")
}

// beside is the directories outside the tree that its modules replace
// modules with by a relative path, each once; a replace inside the tree,
// by absolute path or by version is not one.
func TestBesideIsTheReplacesOutsideTheTree(t *testing.T) {
	t.Parallel()
	root := besideFixture(t)
	parent := filepath.Dir(root)
	got, err := beside(root, []string{".", "sub"}, goEnv(t))
	want := filepath.Join(parent, "sib") + "," +
		filepath.Join(parent, "other")
	if err != nil || strings.Join(got, ",") != want {
		t.Errorf("beside %q, %v; want %s", got, err, want)
	}
	if got, err := beside(root, nil, goEnv(t)); err != nil || got != nil {
		t.Errorf("beside no modules: %q, %v", got, err)
	}
}

// beside refuses a replace that holds the whole tree, and a go.mod go
// cannot read, rather than copying either.
func TestBesideRefusesWhatItCannotCopy(t *testing.T) {
	t.Parallel()
	root := resolved(t)
	put(t, root, "go.mod", "module m\n\ngo 1.27\n\nreplace x => ..\n")
	put(t, root, "bad/go.mod", "module\n")
	_, err := beside(root, []string{"."}, goEnv(t))
	if err == nil || err.Error() !=
		".: go.mod replaces a module with .., which holds the tree" {
		t.Errorf("a replace holding the tree: %v", err)
	}
	_, err = beside(root, []string{"bad"}, goEnv(t))
	if err == nil || !strings.HasPrefix(err.Error(),
		"bad: go mod edit: go: errors parsing") {
		t.Errorf("a go.mod go cannot read: %v", err)
	}
}

// the anti-test: a sibling that is a link to an ancestor of the tree is
// refused as a real ancestor is, since the copy follows the link; one
// that is a link to an ordinary directory is taken.
func TestBesideRefusesALinkToAnAncestorOfTheTree(t *testing.T) {
	t.Parallel()
	parent := resolved(t)
	root := filepath.Join(parent, "a", "tree")
	put(t, root, "go.mod", "module m\n\ngo 1.27\n\n"+
		"replace x => ../up\n")
	if err := os.Symlink(parent, filepath.Join(parent, "a", "up")); err != nil {
		t.Fatal(err)
	}
	_, err := beside(root, []string{"."}, goEnv(t))
	if err == nil || err.Error() != ".: go.mod replaces a module with "+
		"../up, which holds the tree" {
		t.Errorf("a link to an ancestor: %v", err)
	}
	put(t, parent, "far/f.txt", "far\n")
	put(t, root, "go.mod", "module m\n\ngo 1.27\n\n"+
		"replace x => ../up\n")
	if err := os.Remove(filepath.Join(parent, "a", "up")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(parent, "far"),
		filepath.Join(parent, "a", "up")); err != nil {
		t.Fatal(err)
	}
	got, err := beside(root, []string{"."}, goEnv(t))
	if err != nil || len(got) != count.One {
		t.Errorf("a link to a far directory: %q, %v", got, err)
	}
}

// a replace whose directory is not there is refused, and the words name
// the replace and the directory.
func TestBesideNamesAReplaceWhoseDirectoryIsMissing(t *testing.T) {
	t.Parallel()
	root := resolved(t)
	put(t, root, "go.mod", "module m\n\ngo 1.27\n\nreplace x => ../gone\n")
	_, err := beside(root, []string{"."}, goEnv(t))
	if err == nil || !strings.HasPrefix(err.Error(),
		".: go.mod replaces a module with ../gone, which is not there: ") ||
		!strings.Contains(err.Error(), "gone") {
		t.Errorf("a missing directory: %v", err)
	}
}

// each worker's folder holds the tree where it lay beside what it
// replaces with, a directory under its own name and one that is a link
// under the link's name with what the link leads to in it. a directory
// that is not there, or a file in one that cannot be read, fails the copy
// and leaves nothing in the run's folder.
func TestCopyTreesLaysWhatIsBesideBeside(t *testing.T) {
	t.Parallel()
	parent, elsewhere, temp := resolved(t), resolved(t), t.TempDir()
	root := filepath.Join(parent, "a", "tree")
	put(t, root, "keep.txt", "kept\n")
	put(t, parent, "sib/s.txt", "sibling\n")
	put(t, elsewhere, "l.txt", "linked\n")
	link := filepath.Join(parent, "a", "link")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	outside := []string{filepath.Join(parent, "sib"), link}
	two := count.Next(count.One)
	trees, err := copyTrees(context.Background(), root, outside, two, temp)
	if err != nil || len(trees) != two {
		t.Fatalf("%d trees, %v", len(trees), err)
	}
	for i, tree := range trees {
		worker := workerOf(temp, i)
		if tree != filepath.Join(worker, "a", "tree") {
			t.Errorf("tree %d is %s", i, tree)
		}
		for rel, want := range map[string]string{
			"a/tree/keep.txt": "kept\n",
			"sib/s.txt":       "sibling\n",
			"a/link/l.txt":    "linked\n",
		} {
			got, err := os.ReadFile(filepath.Join(worker, rel))
			if err != nil || string(got) != want {
				t.Errorf("worker %d %s: %q, %v", i, rel, got, err)
			}
		}
	}
	gone := []string{filepath.Join(parent, "gone")}
	none := t.TempDir()
	_, err = copyTrees(context.Background(), root, gone, count.One, none)
	if err == nil {
		t.Error("a directory that is not there was laid beside")
	}
	unreadableFile(t, parent, "sib/secret.txt")
	failed := t.TempDir()
	_, err = copyTrees(context.Background(), root, outside, two, failed)
	if err == nil {
		t.Error("a sibling it cannot read was copied")
	}
	for _, folder := range []string{none, failed} {
		if left, _ := os.ReadDir(folder); len(left) != count.Nothing {
			t.Errorf("failed copies left %d in %s", len(left), folder)
		}
	}
}

// with nothing beside it, a tree is copied where it always was: the
// worker's folder is the tree.
func TestCopyTreesWithNothingBesideIsTheWorkersFolder(t *testing.T) {
	t.Parallel()
	root, temp := resolved(t), t.TempDir()
	put(t, root, "keep.txt", "kept\n")
	trees, err := copyTrees(context.Background(), root, nil, count.One, temp)
	if err != nil || len(trees) != count.One ||
		trees[count.First] != workerOf(temp, count.First) {
		t.Fatalf("trees %q, %v", trees, err)
	}
	got, err := os.ReadFile(filepath.Join(trees[count.First], "keep.txt"))
	if err != nil || string(got) != "kept\n" {
		t.Errorf("the copy holds %q, %v", got, err)
	}
}
