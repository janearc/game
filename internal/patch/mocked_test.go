package patch_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/patch"
	"github.com/janearc/game/internal/repo"
)

// mocked is a clone at dir whose git is a mock: the test says what git
// answers, in the order it is asked, and a command the test did not
// expect fails it. no git runs.
func mocked(t *testing.T, dir string) (repo.Repo, *MockRunner) {
	t.Helper()
	git := NewMockRunner(gomock.NewController(t))
	return repo.At(dir, git), git
}

// asked is a git command as the clone sends it: in its own directory,
// with nothing on stdin and no environment of its own.
func asked(git *MockRunner, dir string, args ...string) *gomock.Call {
	return git.EXPECT().Run(dir, "", gomock.Nil(), args)
}

// cleanTree is what git says of a clone that is the top of its own tree
// with nothing changed: the two questions Lay asks before it lays.
func cleanTree(git *MockRunner, dir string) []any {
	return []any{
		asked(git, dir, "rev-parse", "--show-toplevel").Return(dir+"\n", nil),
		asked(git, dir, "status", "--porcelain", "--ignored").Return("", nil),
	}
}

// no patches is nothing to do anywhere, even where there is no tree to
// lay them on: git is not asked at all.
func TestNoPatchesNeedNoTree(t *testing.T) {
	t.Parallel()
	here, _ := mocked(t, t.TempDir())
	results, err := patch.Lay(here, nil, false)
	if err != nil || results != nil {
		t.Errorf("results %v, err %v", results, err)
	}
}

// a directory that is no git tree is said to be one, in git's words, not
// some other trouble found after.
func TestADirectoryThatIsNoTreeIsSaidSo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	asked(git, dir, "rev-parse", "--show-toplevel").
		Return("", errors.New("fatal: not a git repository"))
	_, err := patch.Lay(here, []string{"01.patch"}, false)
	if err == nil || !strings.Contains(err.Error(), "is not a git tree") ||
		!strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("err %v, want it said to be no git tree, in git's words",
			err)
	}
}

// a tree whose index git cannot read is refused with git's words, not
// called a tree with changes.
func TestATreeGitCannotReadIsRefusedWithGitsWords(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	asked(git, dir, "rev-parse", "--show-toplevel").Return(dir+"\n", nil)
	asked(git, dir, "status", "--porcelain", "--ignored").
		Return("", errors.New("fatal: index file corrupt"))
	_, err := patch.Lay(here, []string{"01.patch"}, false)
	if err == nil || strings.Contains(err.Error(), "has changes") ||
		!strings.Contains(err.Error(), "index") {
		t.Errorf("err %v, want git's words about its index", err)
	}
}

// a tree with changes in it is refused before anything is laid: git is
// asked nothing more, so a reset never takes anyone's work.
func TestATreeWithChangesIsRefusedBeforeAnythingIsLaid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	asked(git, dir, "rev-parse", "--show-toplevel").Return(dir+"\n", nil)
	asked(git, dir, "status", "--porcelain", "--ignored").
		Return(" M f\n", nil)
	_, err := patch.Lay(here, []string{"01.patch"}, false)
	if err == nil || !strings.Contains(err.Error(), "has changes") {
		t.Errorf("err %v, want it refused for its changes", err)
	}
}

// a series is laid one patch at a time, each checked and then applied,
// and a dry run resets the clone after the last, ignored files too.
func TestADryRunLaysEachPatchThenResets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	steps := cleanTree(git, dir)
	for _, file := range []string{"01.patch", "02.patch"} {
		steps = append(steps,
			asked(git, dir, "apply", "--check", file).Return("", nil),
			asked(git, dir, "apply", file).Return("", nil))
	}
	steps = append(steps,
		asked(git, dir, "reset", "--quiet", "--hard").Return("", nil),
		asked(git, dir, "clean", "--quiet", "-d", "-x", "--force").
			Return("", nil))
	gomock.InOrder(steps...)
	results, err := patch.Lay(here, []string{"01.patch", "02.patch"}, true)
	if err != nil || len(results) != count.Next(count.One) ||
		!results[count.First].Landed() || !results[count.One].Landed() {
		t.Errorf("results %v, err %v", results, err)
	}
}

// a patch that does not pass git's check is not applied, the clone is
// reset at once, and the error names the patch with git's words.
func TestAPatchThatFailsTheCheckIsNotAppliedAndTheCloneIsReset(
	t *testing.T,
) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	steps := cleanTree(git, dir)
	steps = append(steps,
		asked(git, dir, "apply", "--check", "01-wrong.patch").
			Return("", errors.New("error: patch failed: f:1")),
		asked(git, dir, "reset", "--quiet", "--hard").Return("", nil),
		asked(git, dir, "clean", "--quiet", "-d", "-x", "--force").
			Return("", nil))
	gomock.InOrder(steps...)
	results, err := patch.Lay(here, []string{"01-wrong.patch"}, false)
	if err == nil || !strings.Contains(err.Error(), "01-wrong.patch") ||
		!strings.Contains(err.Error(), "patch failed") ||
		len(results) != count.One || results[count.First].Landed() {
		t.Errorf("results %v, err %v", results, err)
	}
}

// a reset that git refuses after a patch fails is said, since the clone
// may be left half laid.
func TestAResetThatFailsIsSaid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	steps := cleanTree(git, dir)
	steps = append(steps,
		asked(git, dir, "apply", "--check", "01.patch").
			Return("", errors.New("error: patch failed: f:1")),
		asked(git, dir, "reset", "--quiet", "--hard").
			Return("", errors.New("fatal: Unable to create index.lock")))
	gomock.InOrder(steps...)
	_, err := patch.Lay(here, []string{"01.patch"}, false)
	if err == nil || !strings.Contains(err.Error(), "resetting") ||
		!strings.Contains(err.Error(), "index.lock") {
		t.Errorf("err %v, want the failed reset said, in git's words", err)
	}
}

// a patch that passes git's check and then fails to apply is not landed,
// the clone is reset, and the error carries git's words.
func TestApplyFailureAfterCheckRollsBack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	steps := cleanTree(git, dir)
	steps = append(steps,
		asked(git, dir, "apply", "--check", "first.patch").Return("", nil),
		asked(git, dir, "apply", "first.patch").
			Return("", errors.New("apply refused")),
		asked(git, dir, "reset", "--quiet", "--hard").Return("", nil),
		asked(git, dir, "clean", "--quiet", "-d", "-x", "--force").
			Return("", nil))
	gomock.InOrder(steps...)
	results, err := patch.Lay(here, []string{"first.patch"}, false)
	if err == nil || !strings.Contains(err.Error(), "apply refused") ||
		len(results) != count.One || results[count.First].Landed() {
		t.Fatalf("failed apply: %v %v", results, err)
	}
}

// a dry run whose cleaning git refuses says so, with git's words, and
// still gives the result of each patch it laid.
func TestDryRunReportsCleanupFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	steps := cleanTree(git, dir)
	steps = append(steps,
		asked(git, dir, "apply", "--check", "first.patch").Return("", nil),
		asked(git, dir, "apply", "first.patch").Return("", nil),
		asked(git, dir, "reset", "--quiet", "--hard").Return("", nil),
		asked(git, dir, "clean", "--quiet", "-d", "-x", "--force").
			Return("", errors.New("cleanup refused")))
	gomock.InOrder(steps...)
	results, err := patch.Lay(here, []string{"first.patch"}, true)
	if err == nil || !strings.Contains(err.Error(), "patch: cleaning") ||
		!strings.Contains(err.Error(), "cleanup refused") ||
		len(results) != count.One || !results[count.First].Landed() {
		t.Fatalf("cleanup failure: %v %v", results, err)
	}
}

// a top git reports that is not there is an error from looking for it,
// and nothing is laid: the clone is not taken as its own on git's word.
func TestPatchRefusesMissingReportedRoot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	here, git := mocked(t, dir)
	missing := filepath.Join(t.TempDir(), "missing")
	asked(git, dir, "rev-parse", "--show-toplevel").Return(missing+"\n", nil)
	results, err := patch.Lay(here, []string{"first.patch"}, false)
	if !os.IsNotExist(err) || len(results) != count.Nothing {
		t.Fatalf("missing reported root: %v %v", results, err)
	}
}

// the clone's own path is resolved after git names the top of its tree,
// and a failure there is an error, not a tree taken as its own: git
// answers, and the clone is gone before the answer is read.
func TestLayPropagatesSecondPathResolutionFailure(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	clone := filepath.Join(root, "clone")
	writeIn(t, clone, "source", "text")
	here, git := mocked(t, clone)
	asked(git, clone, "rev-parse", "--show-toplevel").DoAndReturn(
		func(string, string, []string, []string) (string, error) {
			return root + "\n", os.RemoveAll(clone)
		})
	if _, err := patch.Lay(here, []string{"unused"}, false); err == nil {
		t.Fatal("second path resolution failure was discarded")
	}
}
