package sweep_test

import (
	"strings"
	"testing"

	"github.com/janearc/game/internal/sweep"
)

// namedTree is a tree with a leak in two files and none in a third.
func namedTree(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"old.md":   "the file was " + machinePath + "\n",
		"new.md":   "the file was " + machinePath + "\n",
		"clean.md": "nothing here\n",
	}
}

// TreeNamed sweeps the files named and no others, with the patterns,
// the never-words, the author and the allowances the whole sweep has,
// and passes over a name the tree does not hold.
func TestTreeNamedSweepsOnlyTheNamedFiles(t *testing.T) {
	never := bakedFrom(t, "a-salt", []string{"zorblax"})
	files := namedTree(t)
	files["secret.txt"] = "the word is zorblax\n"
	files["byline.md"] = "by " + theAuthor + "\n"
	files["allowed.md"] = machinePath + "\n"
	tree := treeFixture(t, files)
	allow := map[string][]string{"allowed.md": {"paths"}}
	named := []string{"new.md", "clean.md", "secret.txt", "byline.md",
		"allowed.md", "gone.md"}
	hits, err := sweep.TreeNamed(tree, "HEAD", named, never, theAuthor,
		allow, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		neverKind + " in secret.txt",
		"machine paths in new.md",
		"the author " + theAuthor + " in byline.md",
	}, "\n")
	if got := kinds(hits); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// the exclude prefixes and the exact paths leave a named file out, as
// they leave it out of the whole sweep.
func TestTreeNamedKeepsTheExceptions(t *testing.T) {
	tree := treeFixture(t, map[string]string{
		"keep/a.md": machinePath + "\n",
		"skip/b.md": machinePath + "\n",
		"exact.md":  machinePath + "\n",
	})
	named := []string{"keep/a.md", "skip/b.md", "exact.md"}
	hits, err := sweep.TreeNamed(tree, "HEAD", named, sweep.Never{}, "",
		nil, []string{"exact.md"}, "skip/")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := kinds(hits), "machine paths in keep/a.md"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// anti-test: no names sweeps nothing, and the whole sweep of the same
// tree still finds every leak.
func TestTreeNamedOfNoNamesFindsNothing(t *testing.T) {
	tree := treeFixture(t, namedTree(t))
	hits, err := sweep.TreeNamed(tree, "HEAD", nil, sweep.Never{}, "",
		nil, nil)
	if err != nil || len(hits) != 0 {
		t.Errorf("no names: %v, %v", hits, err)
	}
	hits, err = sweep.Tree(tree, "HEAD", sweep.Never{}, "", nil)
	want := "machine paths in new.md\nmachine paths in old.md"
	if err != nil || kinds(hits) != want {
		t.Errorf("the whole sweep: %v, %v, want\n%s", hits, err, want)
	}
}
