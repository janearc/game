package stack_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/stack"
)

// cloneWords is what a member's clone sends to git: shallow, at the
// member's ref, from where the member lives, into its directory under
// work, from no directory of its own. the tests name the words
// themselves, so a change in the code's call fails them.
func cloneWords(url, ref, dir string) []string {
	return []string{"clone", "--quiet", "--depth", "1", "--branch", ref,
		"--", url, dir}
}

// cloned is a git that is asked for one clone and makes it: the
// directory, with nothing in it, which is all a build wants of one.
func cloned(dir string) func(string, string, []string, []string) (string,
	error) {
	return func(string, string, []string, []string) (string, error) {
		return "", os.MkdirAll(dir, 0o755)
	}
}

// Clone sends git the clone's words, and git's refusal is the error, in
// git's words.
func TestCloneSendsGitTheCloneWords(t *testing.T) {
	t.Parallel()
	git := NewMockRunner(gomock.NewController(t))
	words := cloneWords("road", "v1", "/work/m")
	gomock.InOrder(
		git.EXPECT().Run("", "", gomock.Nil(), words).Return("", nil),
		git.EXPECT().Run("", "", gomock.Nil(), words).
			Return("", errors.New("fatal: repository 'road' does not exist")),
	)
	if err := stack.Clone(git, "road", "v1", "/work/m"); err != nil {
		t.Errorf("a clone git made: %v", err)
	}
	err := stack.Clone(git, "road", "v1", "/work/m")
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("a clone git refused: %v", err)
	}
}

// the anti-test: a clone with nothing to run git is refused, saying so,
// and does not panic. Options built without Build, or a Repo given no
// runner, reach Clone this way.
func TestCloneWithNothingToRunGitIsRefused(t *testing.T) {
	t.Parallel()
	err := stack.Clone(nil, "road", "v1", "/work/m")
	if err == nil || !strings.Contains(err.Error(), "nothing runs git") {
		t.Errorf("a clone with no git: %v", err)
	}
}

// a member whose clone git refuses once is tried again after a wait, and
// built once the clone is made: the row says ok, and the refusal was
// said. no git runs; a mock answers for it.
func TestAMemberIsClonedAgainAfterGitRefusesOnce(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := filepath.Join(work, "m")
	git := NewMockRunner(gomock.NewController(t))
	words := cloneWords("road", "v1", dir)
	gomock.InOrder(
		git.EXPECT().Run("", "", gomock.Nil(), words).
			Return("", errors.New("fatal: unable to access 'road'")),
		git.EXPECT().Run("", "", gomock.Nil(), words).DoAndReturn(cloned(dir)),
	)
	slept := &waited{}
	var said bytes.Buffer
	options := made([]stack.Member{stack.Named("m", "v1")}, work, passing).
		Cloning(git).Trying(count.Next(count.One)).
		Sleeping(slept.record).Saying(&said).From(roads{"m": "road"}.at)
	got := ranOne(t, options)
	if got.result != "ok" || len(slept.seen) != count.One ||
		!strings.Contains(said.String(), "clone failed") {
		t.Errorf("row %+v, slept %v, said %q", got, slept.seen, said.String())
	}
}

// a member whose clone git refuses every time is failed at clone, after
// as many tries as asked, the failure said between them and not after
// the last.
func TestAMemberGitNeverClonesIsFailedAtClone(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	git := NewMockRunner(gomock.NewController(t))
	git.EXPECT().Run("", "", gomock.Nil(),
		cloneWords("road", "v1", filepath.Join(work, "m"))).
		Return("", errors.New("fatal: unable to access 'road'")).
		Times(count.Next(count.One))
	var said bytes.Buffer
	options := made([]stack.Member{stack.Named("m", "v1")}, work, passing).
		Cloning(git).Trying(count.Next(count.One)).Saying(&said).
		From(roads{"m": "road"}.at)
	got := ranOne(t, options)
	if got.result != "failed at clone" ||
		strings.Count(said.String(), "clone failed") != count.One {
		t.Errorf("row %+v, said %q", got, said.String())
	}
}
