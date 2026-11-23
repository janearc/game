package contain_test

import (
	"errors"
	"io/fs"
	"os"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/contain"
)

// superuser is the id root runs as, defined by the system.
const superuser = 0

// stays is the error of a Make whose laying fails and whose removal
// fails too, because the folder the world is in was shut after the world
// was made. It gives the folder back when the test ends.
func stays(t *testing.T, broke error) error {
	t.Helper()
	place := t.TempDir()
	t.Cleanup(func() { _ = os.Chmod(place, 0o700) })
	files := NewMockFiles(gomock.NewController(t))
	files.EXPECT().Mkdir(gomock.Any(), gomock.Any()).
		DoAndReturn(func(string, fs.FileMode) error {
			if err := os.Chmod(place, 0o500); err != nil {
				return err
			}
			return broke
		})
	_, err := contain.Make(files, place, nil, where)
	return err
}

// a world that cannot be laid and cannot be removed says both: the
// folder that stayed is in the error, beside why the laying failed.
func TestAWorldThatStaysSaysSo(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == superuser {
		t.Skip("root removes from every folder")
	}
	broke := errors.New("no room")
	err := stays(t, broke)
	if !errors.Is(err, broke) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("Make returned %v", err)
	}
}

// openFiles is how many files this process holds open, as /dev/fd says.
func openFiles(t *testing.T) int {
	t.Helper()
	held, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skipf("no /dev/fd to count open files by: %v", err)
	}
	return len(held)
}

// a world that stays after a failed laying does not keep its root open:
// no one is left to try the removal again. The test runs alone, since
// the count is the whole process's.
func TestAWorldThatStaysDoesNotKeepItsRootOpen(t *testing.T) {
	if os.Geteuid() == superuser {
		t.Skip("root removes from every folder")
	}
	before := openFiles(t)
	if err := stays(t, errors.New("no room")); err == nil {
		t.Fatal("a world that stayed was made")
	}
	if after := openFiles(t); after != before {
		t.Errorf("open files went from %d to %d", before, after)
	}
}

// the anti-test: a world that was laid keeps its root open until it is
// removed, and a Remove that fails can be called again once what stopped
// it is cleared.
func TestARemovalThatFailedCanBeTriedAgain(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == superuser {
		t.Skip("root removes from every folder")
	}
	place := t.TempDir()
	t.Cleanup(func() { _ = os.Chmod(place, 0o700) })
	world, err := contain.Make(contain.Disk(), place, nil, where)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(place, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := world.Remove(); err == nil {
		t.Fatal("a world in a shut folder was removed")
	}
	if err := os.Chmod(place, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := world.Remove(); err != nil {
		t.Errorf("the second removal: %v", err)
	}
	if _, err := os.Stat(world.Dir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the world is still there: %v", err)
	}
}

// the anti-test: a world that cannot be laid and is removed cleanly says
// only why it could not be laid.
func TestAWorldRemovedCleanlySaysOnlyWhyItFailed(t *testing.T) {
	t.Parallel()
	place := t.TempDir()
	broke := errors.New("no room")
	files := NewMockFiles(gomock.NewController(t))
	files.EXPECT().Mkdir(gomock.Any(), gomock.Any()).Return(broke)
	_, err := contain.Make(files, place, nil, where)
	if err == nil || err.Error() != broke.Error() {
		t.Errorf("Make returned %v", err)
	}
}
