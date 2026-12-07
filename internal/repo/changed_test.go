package repo_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/repo"
)

// changedGit is a repository whose git is a mock that is asked, in
// order, whether the revision is a commit and then for the diff, and that
// answers each as given. a test that expects no diff gives none.
func changedGit(
	t *testing.T, rev string, verified error, diff string,
) repo.Repo {
	t.Helper()
	git := NewMockRunner(gomock.NewController(t))
	verify := git.EXPECT().Run("/work", "", gomock.Nil(),
		[]string{"rev-parse", "--verify", "--quiet", rev + "^{commit}"}).
		Return("abc123\n", verified)
	if verified == nil {
		git.EXPECT().Run("/work", "", gomock.Nil(), []string{"diff",
			"--name-only", "-z", "--no-renames", "--diff-filter=AM",
			rev, "HEAD", "--"}).After(verify).Return(diff, nil)
	}
	return repo.At("/work", git)
}

// Changed gives the files git lists as added or modified, each as git
// names it, with a space kept and the empty piece after the last nul
// left out. the diff is asked to leave out deleted files and renames.
func TestChangedListsWhatGitNames(t *testing.T) {
	t.Parallel()
	work := changedGit(t, "v1", nil, "a.go\x00docs/ b.md\x00")
	got, err := work.Changed("v1", "HEAD")
	if want := []string{"a.go", "docs/ b.md"}; err != nil ||
		!slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

// a diff with nothing in it is no files and no error.
func TestChangedOfNothingIsNothing(t *testing.T) {
	t.Parallel()
	got, err := changedGit(t, "v1", nil, "").Changed("v1", "HEAD")
	if err != nil || len(got) != 0 {
		t.Errorf("got %q, %v, want nothing", got, err)
	}
}

// anti-test: a revision git cannot find is refused, by name, and the
// diff is never asked for.
func TestChangedRefusesARevisionGitCannotFind(t *testing.T) {
	t.Parallel()
	work := changedGit(t, "no-such-rev", errors.New("exit status 1"), "")
	_, err := work.Changed("no-such-rev", "HEAD")
	if err == nil || !strings.Contains(err.Error(), `"no-such-rev"`) {
		t.Errorf("the error does not name the revision: %v", err)
	}
}

// anti-test: a revision that begins with a hyphen would be read by git
// as an option. it is refused before git is asked anything.
func TestChangedRefusesARevisionThatIsAnOption(t *testing.T) {
	t.Parallel()
	git := NewMockRunner(gomock.NewController(t))
	_, err := repo.At("/work", git).Changed("--output=x", "HEAD")
	if err == nil || !strings.Contains(err.Error(), `"--output=x"`) {
		t.Errorf("the error does not name the revision: %v", err)
	}
}

// BlobsNamed reads only the files named that the tree holds. a name
// the tree does not hold is passed over, an exact path is left unread,
// and an exclude prefix still leaves its files out.
func TestBlobsNamedReadsOnlyTheNamedFiles(t *testing.T) {
	t.Parallel()
	work, _ := fixture(t)
	for _, each := range []struct {
		name                  string
		named, exclude, exact []string
		want                  []string
	}{
		{"one", []string{"docs/b.txt", "absent.txt"}, nil, nil,
			[]string{"docs/b.txt"}},
		{"both", []string{"a.txt", "docs/b.txt"}, nil, nil,
			[]string{"a.txt", "docs/b.txt"}},
		{"none named", nil, nil, nil, nil},
		{"exact", []string{"a.txt", "docs/b.txt"}, nil,
			[]string{"a.txt"}, []string{"docs/b.txt"}},
		{"excluded", []string{"a.txt", "docs/b.txt"},
			[]string{"docs/"}, nil, []string{"a.txt"}},
	} {
		got := &gathered{}
		err := work.BlobsNamed("HEAD", each.named, each.exclude,
			each.exact, got.take)
		if err != nil || !slices.Equal(got.names, each.want) {
			t.Errorf("%s: read %q, %v, want %q", each.name, got.names,
				err, each.want)
		}
	}
}
