package main

import (
	"errors"
	"os"
	"testing"

	"github.com/janearc/game/internal/count"
)

// readFails is a reader whose first read fails.
type readFails struct{ err error }

// Read fails with the reader's error.
func (broken readFails) Read([]byte) (int, error) { return 0, broken.err }

// locking is a reader that shuts its folder against removals, as a
// folder gone read-only does, and then fails.
type locking struct {
	dir string
	err error
}

// Read shuts the folder, so a file in it can be written but not removed,
// and fails.
func (shutting locking) Read([]byte) (int, error) {
	if err := os.Chmod(shutting.dir, 0o500); err != nil {
		return 0, err
	}
	return 0, shutting.err
}

// a copy that fails takes its staged file with it, and the error is the
// copy's own, unchanged.
func TestAFailedStageLeavesNoFileBehind(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	broke := errors.New("read failed")
	_, err := stageCopy(readFails{broke}, dir, runnable)
	if err == nil || err.Error() != broke.Error() {
		t.Errorf("a failed copy said %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != count.Nothing {
		t.Errorf("a failed copy left %v", left)
	}
}

// a staged file that cannot be removed is in the error beside the
// copy's, so it is not found later by chance.
func TestAFailedStageSaysWhenItsFileStayed(t *testing.T) {
	t.Parallel()
	if asRoot() {
		t.Skip("root removes from every folder")
	}
	dir := t.TempDir()
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	broke := errors.New("read failed")
	_, err := stageCopy(locking{dir, broke}, dir, runnable)
	if !errors.Is(err, broke) || !errors.Is(err, os.ErrPermission) {
		t.Errorf("a copy whose file stayed said %v", err)
	}
}
