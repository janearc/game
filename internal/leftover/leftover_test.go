package leftover_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/leftover"
)

// a staged file that is there is removed, and nothing is said.
func TestRemoveTakesTheFileAway(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "staged")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := leftover.Remove(path); err != nil {
		t.Fatalf("a file removed: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
}

// the anti-test: a file already gone is no failure, so a caller that
// joins the result to its own error adds nothing to it.
func TestAntiRemoveOfAFileAlreadyGoneIsNoFailure(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "never-staged")
	if err := leftover.Remove(missing); err != nil {
		t.Errorf("a file that was not there: %v", err)
	}
	cause := errors.New("copy failed")
	joined := errors.Join(cause, leftover.Remove(missing))
	if joined.Error() != cause.Error() {
		t.Errorf("the cause became %q", joined)
	}
}

// a file that stays is said, with its path, beside the cause.
func TestRemoveSaysWhatStayed(t *testing.T) {
	t.Parallel()
	stays := filepath.Join(t.TempDir(), "full")
	if err := os.Mkdir(stays, 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(stays, "kept")
	if err := os.WriteFile(inside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("copy failed")
	joined := errors.Join(cause, leftover.Remove(stays))
	if !errors.Is(joined, cause) || !strings.Contains(joined.Error(), stays) {
		t.Errorf("the failure left out what stayed: %q", joined)
	}
}
