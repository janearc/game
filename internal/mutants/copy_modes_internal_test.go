package mutants

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// underUmask is mode as a file made with it comes out under this
// process's umask, found by making a file with every bit asked for.
func underUmask(t *testing.T, mode os.FileMode) os.FileMode {
	t.Helper()
	probe := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(probe, nil, 0o777); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(probe)
	if err != nil {
		t.Fatal(err)
	}
	return mode & info.Mode().Perm()
}

// a file the copy makes keeps the mode it had, less what the umask takes
// from any file made: the owner's program stays a program, and a private
// file stays private.
func TestACopiedFileKeepsItsMode(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	modes := map[string]os.FileMode{"run.sh": 0o755, "private": 0o600}
	for name, mode := range modes {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte("x"), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if err := copyTree(context.Background(), root, dir); err != nil {
		t.Fatal(err)
	}
	for name, mode := range modes {
		info, err := os.Stat(filepath.Join(dir, name))
		want := underUmask(t, mode)
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s copied as %v, %v, want %v", name, info, err, want)
		}
	}
}

// the anti-test: a link in the tree is not followed, so what it points
// at, inside the tree or out of it, is not copied.
func TestACopyDoesNotFollowALink(t *testing.T) {
	t.Parallel()
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := copyTree(context.Background(), root, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "link")); err == nil {
		t.Error("a link in the tree was copied")
	}
}
