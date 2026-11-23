package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/count"
)

// the anti-test: an install still leaves the program runnable and its
// signature readable by every account, since the folder it installs
// into may be one they all run from.
func TestInstallKeepsTheProgramRunnableAndTheSignatureReadable(
	t *testing.T,
) {
	t.Parallel()
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.WriteFile(source, []byte("game"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source+".sig", []byte("sig"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "bin")
	if err := installGame(source, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{
		"game": 0o755, "game.sig": 0o644,
	} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s installed as %v, %v, want %v", name, info, err, want)
		}
	}
}

// the tables game keeps under bin/stack are their owner's alone, and so
// is the folder, which no other account enters.
func TestKeepSizesWritesForTheOwnerAlone(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := keepSizes(root, "table", "files"); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(root, "bin", "stack")
	for _, name := range []string{"sizes.txt", "tokens.txt"} {
		info, err := os.Stat(filepath.Join(kept, name))
		if err != nil || info.Mode().Perm() != ownerWrites {
			t.Errorf("%s is %v, %v", name, info, err)
		}
	}
	info, err := os.Stat(kept)
	if err != nil || info.Mode().Perm()&0o007 != count.Nothing {
		t.Errorf("bin/stack is %v, %v", info, err)
	}
}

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

// whichever of the folders under bin is made first, bin itself is made
// open to every account, since a build's programs are run by others, and
// the folders under it are not.
func TestBinIsOpenWhicheverFolderUnderItIsMadeFirst(t *testing.T) {
	t.Parallel()
	for name, making := range map[string]func(string) error{
		"bin/stack": func(root string) error {
			return keepSizes(root, "table", "files")
		},
		"bin/.cover": makeProfileFolder,
		"bin":        makeBin,
	} {
		root := t.TempDir()
		if err := making(root); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(root, "bin"))
		want := underUmask(t, binMode)
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("bin made first by %s is %v, %v, want %v",
				name, info, err, want)
		}
	}
}

// the anti-test: bin/.cover and bin/stack are the group's and not
// others'.
func TestTheFoldersUnderBinAreClosedToOthers(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := makeProfileFolder(root); err != nil {
		t.Fatal(err)
	}
	if err := keepSizes(root, "table", "files"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bin/.cover", "bin/stack"} {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(name)))
		want := underUmask(t, folderMode)
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s is %v, %v, want %v", name, info, err, want)
		}
	}
}
