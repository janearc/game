package contain

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// seenDirectory models a directory replaced with a symlink after WalkDir
// observed its type but before the callback opens the name.
type seenDirectory struct{ fs.DirEntry }

func (seenDirectory) IsDir() bool { return true }

func TestOwnersAgainRefusesSwappedOutsideSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.Mkdir(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outside, 0o700) })
	link := filepath.Join(dir, "was-a-directory")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	world := &World{dir: dir, root: root}
	if err := world.ownersAgain("was-a-directory", seenDirectory{entries[0]}, nil); err == nil {
		t.Fatal("followed a replacement symlink outside the world")
	}
	info, err := os.Stat(outside)
	if err != nil || info.Mode().Perm() != 0o500 {
		t.Fatalf("outside mode changed: %v, %v", info, err)
	}
}

// Rebinding the world name while contents are being removed cannot make
// root-scoped removal follow the new name and delete the replacement.
func TestEmptyUsesPinnedWorldAfterReplacement(t *testing.T) {
	parent := t.TempDir()
	original := filepath.Join(parent, "world")
	if err := os.Mkdir(original, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(original, "mine"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(original)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	world := &World{dir: original, root: root}
	moved := filepath.Join(parent, "moved")
	if err := os.Rename(original, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(original, 0o700); err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(original, "keep")
	if err := os.WriteFile(replacement, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := world.empty(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(replacement); err != nil {
		t.Fatalf("replacement was touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moved, "mine")); !os.IsNotExist(err) {
		t.Fatalf("original content remains: %v", err)
	}
	if err := world.sameDirectory(); err == nil {
		t.Fatal("replacement was accepted")
	}
}
