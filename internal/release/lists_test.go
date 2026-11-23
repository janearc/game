package release_test

import (
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/release"
	"github.com/janearc/game/internal/repo"
	"go.uber.org/mock/gomock"
)

// working lists are the files a release never carries: a project's
// TODO and REMAINING, with or without an extension, in any case, at any
// depth. These tests put HOME in a temporary directory so git reads no
// real config; that is why none of them is parallel.

// listed are the names the rule leaves out.
var listed = []string{
	"TODO", "TODO.md", "todo.txt", "REMAINING.md", "lower/remaining.md",
	"Remaining", "deep/er/est/TODO.md", "a/b/c/remaining.txt",
}

// kept are names close enough to fool the rule, and are not lists.
var kept = []string{
	"TODO-list-design.md", "todos.go", "REMAINING-work.md",
	"mytodo.md", "todo.md.bak", "notes/TODOS.md", "remainings",
	".todo", "todo.d/keep.txt", "keep.md",
}

// homeless points HOME at a temporary directory for one test.
func homeless(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
}

// withFiles commits files, each containing its own name, to the
// fixture's private repository.
func withFiles(t *testing.T, names ...string) (repo.Repo, string) {
	t.Helper()
	priv, dist := fixture(t)
	files := map[string]string{}
	for _, name := range names {
		files[name] = name + "\n"
	}
	addFiles(t, priv.Dir(), files)
	return priv, dist
}

// treeFiles is every file in a tree.
func treeFiles(t *testing.T, priv repo.Repo, tree string) []string {
	t.Helper()
	out, err := priv.Git("ls-tree", "-r", "--name-only", tree)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(out)
}

// sortedTree is the files of a tree, sorted, on one line.
func sortedTree(t *testing.T, priv repo.Repo, tree string) string {
	t.Helper()
	files := treeFiles(t, priv, tree)
	return strings.Join(sorted(files), " ")
}

func sorted(names []string) []string {
	made := append([]string(nil), names...)
	sort.Strings(made)
	return made
}

// a diff leaves every working list out of the tree it would send, says
// which it left, and sends the rest.
func TestDiffLeavesWorkingListsOut(t *testing.T) {
	homeless(t)
	everything := append([]string{}, listed...)
	everything = append(everything, kept...)
	priv, dist := withFiles(t, everything...)
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	diff, err := release.Diff(priv, opts)
	if err != nil {
		t.Fatal(err)
	}
	tree := diff.Tree()
	have := strings.Join(treeFiles(t, priv, tree), " ")
	for _, name := range listed {
		if strings.Contains(" "+have+" ", " "+name+" ") {
			t.Errorf("%s was sent", name)
		}
	}
	for _, name := range kept {
		if !strings.Contains(" "+have+" ", " "+name+" ") {
			t.Errorf("%s was left out, and is not a list", name)
		}
	}
	got := strings.Join(diff.Left(), "|")
	want := strings.Join(sorted(listed), "|")
	if got != want {
		t.Errorf("left out %q, want %q", got, want)
	}
}

// the anti-test: a tree of names that only resemble lists leaves nothing out.
func TestDiffLeavesResemblancesAlone(t *testing.T) {
	homeless(t)
	priv, dist := withFiles(t, kept...)
	diff, err := release.Diff(priv,
		release.For("x", dist, "v1").Swept(sworn, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	left := diff.Left()
	if !count.None(len(left)) {
		t.Errorf("left out %v", left)
	}
}

// the commit a release prepares has none of them either, and a name
// with glob characters is a literal one: a directory called star holds
// a list, and a sibling file is not taken with it.
func TestPrepareLeavesWorkingListsOutAndReadsNamesLiterally(t *testing.T) {
	homeless(t)
	priv, dist := withFiles(t, "*/TODO.md", "*/keep.md", "x.md", "TODO.md")
	res, err := release.Prepare(priv,
		release.For("x", dist, "v1").Swept(sworn, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	tree := res.Tree()
	got := sortedTree(t, priv, tree)
	if got != "*/keep.md a.txt b.txt x.md" {
		t.Errorf("the release carries %q", got)
	}
}

// an omit line still works beside the rule, and the rule needs no line.
func TestOmitLineStillWorksBesideTheRule(t *testing.T) {
	homeless(t)
	priv, dist := withFiles(t, "TODO.md", "road/notes.md", "keep.md")
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil).
		Omitting([]string{"road/"})
	diff, err := release.Diff(priv, opts)
	if err != nil {
		t.Fatal(err)
	}
	tree := diff.Tree()
	got := sortedTree(t, priv, tree)
	if got != "a.txt b.txt keep.md" {
		t.Errorf("the diff carries %q", got)
	}
}

// the omission is visible even when dist already has the tree.
func TestSameTreeStillSaysWhatWasLeftOut(t *testing.T) {
	homeless(t)
	priv, dist := withFiles(t, "TODO.md")
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(priv, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := release.Push(priv, opts); err != nil {
		t.Fatal(err)
	}
	diff, err := release.Diff(priv, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !diff.Same() || strings.Join(diff.Left(), "|") != "TODO.md" {
		t.Errorf("same %v, left %v", diff.Same(), diff.Left())
	}
}

// a stack leaves them out too, in the root and in every member.
func TestStackLeavesWorkingListsOut(t *testing.T) {
	homeless(t)
	own, dist, members := stackFixture(t)
	addFiles(t, own.Dir(), map[string]string{
		"TODO.md": "x\n", "docs/Remaining.txt": "x\n", "todos.go": "x\n"})
	out, err := release.Stack(own, stackOptions(dist), members)
	if err != nil {
		t.Fatal(err)
	}
	commit := out.Commit()
	got := strings.Join(filesAt(t, own, commit), " ")
	for _, name := range []string{"TODO.md", "Remaining.txt"} {
		if strings.Contains(got, name) {
			t.Errorf("the stack carries %s: %s", name, got)
		}
	}
	if !strings.Contains(got, "todos.go") {
		t.Errorf("the stack lost todos.go: %s", got)
	}
}

func TestStackLeavesMembersListsOut(t *testing.T) {
	homeless(t)
	own, dist, members := stackFixture(t)
	root := filepath.Dir(own.Dir())
	atA := filepath.Join(root, "a")
	addFiles(t, atA, map[string]string{
		"TODO": "x\n", "todo-notes.md": "x\n"})
	out, err := release.Stack(own, stackOptions(dist), members)
	if err != nil {
		t.Fatal(err)
	}
	commit := out.Commit()
	files := filesAt(t, own, commit)
	got := " " + strings.Join(files, " ") + " "
	if strings.Contains(got, " a/TODO ") {
		t.Errorf("the member's list was sent: %s", got)
	}
	if !strings.Contains(got, " a/todo-notes.md ") {
		t.Errorf("the member's notes were lost: %s", got)
	}
}

// git failing to list is an error, in a diff and in a stack.
func TestListingFailuresAreErrors(t *testing.T) {
	homeless(t)
	ctrl := gomock.NewController(t)
	runner := NewMockRunner(ctrl)
	boom := errors.New("no listing")
	runner.EXPECT().Run("d", "", gomock.Any(),
		[]string{"ls-tree", "-r", "-z", "--name-only", "HEAD"}).
		Return("", boom)
	here := repo.At("d", runner)
	_, err := release.Diff(here, release.For("x", "dist", "v1"))
	if !errors.Is(err, boom) {
		t.Errorf("a failed listing: %v", err)
	}
}

// verbed matches the git call whose first word is the verb.
type verbed string

func (verb verbed) Matches(args any) bool {
	said, ok := args.([]string)
	return ok && slices.Index(said, string(verb)) == count.First
}

func (verb verbed) String() string { return "git " + string(verb) }

// a stack whose scratch index cannot be listed, or cannot have its lists
// taken out, is refused with git's own words. Every other call goes to
// the real git, as it would.
func TestStackRefusesWhenItCannotLeaveTheListsOut(t *testing.T) {
	homeless(t)
	for _, verb := range []string{"ls-files", "rm"} {
		own, dist, members := stackFixture(t)
		addFiles(t, own.Dir(), map[string]string{"TODO.md": "x\n"})
		ctrl := gomock.NewController(t)
		runner := NewMockRunner(ctrl)
		boom := errors.New("refused " + verb)
		runner.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
			verbed(verb)).Return("", boom).MinTimes(count.One)
		runner.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
			gomock.Any()).DoAndReturn(repo.Exec().Run).AnyTimes()
		here := repo.At(own.Dir(), runner)
		_, err := release.Stack(here, stackOptions(dist), members)
		if !errors.Is(err, boom) {
			t.Errorf("%s: %v", verb, err)
		}
	}
}
