package stack_test

import (
	"os"
	"path/filepath"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/stack"
)

// superuser is the id root runs as, defined by the system.
const superuser = 0

// underUmask is mode as a folder made with it comes out under this
// process's umask, found by making a folder with every bit asked for.
func underUmask(t *testing.T, mode os.FileMode) os.FileMode {
	t.Helper()
	probe := filepath.Join(t.TempDir(), "probe")
	if err := os.Mkdir(probe, 0o777); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(probe)
	if err != nil {
		t.Fatal(err)
	}
	return mode & info.Mode().Perm()
}

// a member's old clone that cannot be cleared fails the member at clone
// without a word to git, since a clone into what is left would fail
// with git's reason and not the real one.
func TestAnOldCloneThatCannotBeClearedFailsTheMember(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == superuser {
		t.Skip("root removes from every folder")
	}
	work := t.TempDir()
	shut := filepath.Join(work, "m", "shut")
	if err := os.MkdirAll(shut, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shut, "kept"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shut, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
	git := NewMockRunner(gomock.NewController(t))
	options := made([]stack.Member{stack.Named("m", "v1")}, work, passing).
		Cloning(git).From(roads{"m": "road"}.at)
	if got := ranOne(t, options); got.result != "failed at clone" {
		t.Errorf("row %+v", got)
	}
}

// the anti-test: an old clone that can be cleared is cleared and the
// member is cloned afresh, as before.
func TestAnOldCloneThatCanBeClearedIsClonedAgain(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := filepath.Join(work, "m")
	if err := os.MkdirAll(filepath.Join(dir, "old"), 0o700); err != nil {
		t.Fatal(err)
	}
	git := NewMockRunner(gomock.NewController(t))
	git.EXPECT().Run("", "", gomock.Nil(), cloneWords("road", "v1", dir)).
		DoAndReturn(cloned(dir))
	options := made([]stack.Member{stack.Named("m", "v1")}, work, passing).
		Cloning(git).From(roads{"m": "road"}.at)
	if got := ranOne(t, options); got.result != "ok" {
		t.Errorf("row %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "old")); err == nil {
		t.Error("the old clone was left in the new one")
	}
}

// the work folder a build makes is closed to accounts that are not the
// owner or the owner's group.
func TestTheWorkFolderIsMadeClosedToOthers(t *testing.T) {
	t.Parallel()
	work := filepath.Join(t.TempDir(), "work")
	dir := filepath.Join(work, "m")
	git := NewMockRunner(gomock.NewController(t))
	git.EXPECT().Run("", "", gomock.Nil(), cloneWords("road", "v1", dir)).
		DoAndReturn(cloned(dir))
	options := made([]stack.Member{stack.Named("m", "v1")}, work, passing).
		Cloning(git).From(roads{"m": "road"}.at)
	if got := ranOne(t, options); got.result != "ok" {
		t.Fatalf("row %+v", got)
	}
	info, err := os.Stat(work)
	if err != nil || info.Mode().Perm()&0o007 != count.Nothing {
		t.Errorf("the work folder is %v, %v", info, err)
	}
}
