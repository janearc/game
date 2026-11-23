package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/lanes"
)

// shutOnTelling is the writer a waiting run is told where it stands on.
// The first time it is told it shuts the queue's folder against removals,
// as a folder gone read-only does, and stops the wait.
type shutOnTelling struct {
	dir    string
	cancel context.CancelFunc
}

// Write shuts the folder and stops the wait.
func (shutting shutOnTelling) Write(said []byte) (int, error) {
	err := os.Chmod(shutting.dir, 0o500)
	shutting.cancel()
	return len(said), err
}

// a run stopped while it waited, that then cannot take its ticket out of
// the queue, says so beside why it stopped. The message on the ordinary
// path, where it can, is the one TestTakeLaneWaitsAndSaysWhy holds.
func TestAWaitThatStopsSaysWhenItCouldNotLeave(t *testing.T) {
	if asRoot() {
		t.Skip("root removes from every folder")
	}
	freshHome(t)
	holdLane(t, testsLane)
	dir, err := laneFolder(testsLane)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, laneFolder0) })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	_, err = takeLane(ctx, testsLane, lanes.Of("/x"),
		shutOnTelling{dir: dir, cancel: cancel})
	if err == nil || !errors.Is(err, os.ErrPermission) ||
		!strings.HasPrefix(err.Error(),
			"stopped while waiting for a tests lane") {
		t.Fatalf("a run that could not leave said: %v", err)
	}
}

// stubGit puts a git first on PATH that refuses to init when asked to,
// and is the real git otherwise.
func stubGit(t *testing.T, refuseInit bool) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	script := "#!/bin/sh\n"
	if refuseInit {
		script += "for word in \"$@\"; do\n" +
			"  [ \"$word\" = init ] && exit 1\n" +
			"done\n"
	}
	script += "exec " + real + " \"$@\"\n"
	dir := t.TempDir()
	err = os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// a scratch repository that git cannot initialise is removed, and the
// error is git's.
func TestAScratchThatCannotBeInitialisedIsRemoved(t *testing.T) {
	here := signingTree(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	stubGit(t, true)
	if _, err := readyScratch(here); err == nil {
		t.Fatal("a scratch repository git refused was made")
	}
	if left, _ := os.ReadDir(temp); len(left) != 0 {
		t.Errorf("a scratch repository that failed left %v", left)
	}
}

// the anti-test: one that git initialises is kept, and is a repository.
func TestAScratchThatIsInitialisedIsKept(t *testing.T) {
	here := signingTree(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	stubGit(t, false)
	scratch, err := readyScratch(here)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(scratch, "HEAD")); err != nil {
		t.Errorf("the scratch repository is not one: %v", err)
	}
}
