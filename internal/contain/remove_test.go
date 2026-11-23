package contain_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/contain"
)

// locked is a folder in dir that a test left read-only, holding a file
// and a read-only folder of its own, as a test ended before it gave the
// modes back leaves one.
func locked(t *testing.T, dir string) string {
	t.Helper()
	outer := filepath.Join(dir, "locked")
	inner := filepath.Join(outer, "inner")
	if err := os.MkdirAll(inner, openMode); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(inner, "kept")
	if err := os.WriteFile(kept, []byte("x"), fileMode); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{inner, outer} {
		if err := os.Chmod(folder, closedMode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(opening{path: folder}.open)
	}
	return outer
}

// a world with a read-only folder in it is removed whole, and removing it
// again is no error.
func TestAWorldWithAReadOnlyFolderIsRemovedWhole(t *testing.T) {
	t.Parallel()
	world, err := contain.Make(contain.Disk(), t.TempDir(), nil, where)
	if err != nil {
		t.Fatal(err)
	}
	locked(t, world.Tmp())
	if err := world.Remove(); err != nil {
		t.Fatalf("removing the world: %v", err)
	}
	if _, err := os.Stat(world.Dir()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the world is still there: %v", err)
	}
	if err := world.Remove(); err != nil {
		t.Fatalf("removing a world gone: %v", err)
	}
}

// the anti-test: the same folder is not removed by os.RemoveAll alone, so
// the test above can fail.
func TestAntiAReadOnlyFolderStaysForRemoveAll(t *testing.T) {
	t.Parallel()
	outer := locked(t, t.TempDir())
	if err := os.RemoveAll(outer); err == nil {
		t.Fatal("os.RemoveAll took a read-only folder")
	}
}

// A worker can replace a name in its world with a symlink; cleanup must not
// chmod the directory on the other side of that link.
func TestRemoveDoesNotChmodOutsideSymlink(t *testing.T) {
	world, err := contain.Make(contain.Disk(), t.TempDir(), nil, where)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.Mkdir(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outside, 0o700) })
	if err := os.Symlink(outside, filepath.Join(world.Tmp(), "escape")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := world.Remove(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(outside)
	if err != nil || info.Mode().Perm() != 0o500 {
		t.Fatalf("outside mode changed: %v, %v", info, err)
	}
}

// The path originally allocated to the world can be rebound. Never accept
// a replacement directory as the world or mutate its contents.
func TestRemoveRefusesReplacedWorld(t *testing.T) {
	parent := t.TempDir()
	world, err := contain.Make(contain.Disk(), parent, nil, where)
	if err != nil {
		t.Fatal(err)
	}
	moved := world.Dir() + "-moved"
	if err := os.Rename(world.Dir(), moved); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, world.Dir()); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := world.Remove(); err == nil {
		t.Fatal("removed a replacement world")
	}
	if err := os.Remove(world.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(moved, world.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := world.Remove(); err != nil {
		t.Fatal(err)
	}
}
