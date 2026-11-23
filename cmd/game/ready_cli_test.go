package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadyDefaultsToCurrentBranchAndShowsNewTips(t *testing.T) {
	work, _ := readyFixture(t)
	gitAt(t, work, "branch", "included")
	readyCommit(t, work, "rc.txt", "release\n")
	gitAt(t, work, "checkout", "-q", "-b", "shared")
	readyCommit(t, work, "shared.txt", "shared\n")
	shared := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "branch", "shared-alias")
	gitAt(t, work, "checkout", "-q", "-b", "left")
	readyCommit(t, work, "left.txt", "left\n")
	gitAt(t, work, "checkout", "-q", "shared")
	gitAt(t, work, "checkout", "-q", "-b", "right")
	readyCommit(t, work, "right.txt", "right\n")
	gitAt(t, work, "push", "-q", "origin", "included", "shared", "left", "right")
	gitAt(t, work, "checkout", "-q", "rc")
	gitAt(t, work, "checkout", "-q", "-b", "local-only")
	readyCommit(t, work, "private.txt", "private\n")
	gitAt(t, work, "checkout", "-q", "rc")
	home := t.TempDir()
	var out, errs bytes.Buffer
	child := gameIn(t, work, home, &out, &errs, "ready")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("ready exit %d: %s\n%s", code, &out, &errs)
	}
	said := out.String()
	for _, want := range []string{"RC refs/heads/rc at", "refs/heads/left",
		"refs/heads/right", "refs/heads/shared-alias", "also contains"} {
		if !strings.Contains(said, want) {
			t.Errorf("missing %q in:\n%s", want, said)
		}
	}
	if strings.Contains(said, "refs/heads/included") ||
		strings.Contains(said, "refs/heads/local-only") ||
		strings.Contains(said, "already in RC") {
		t.Errorf("ready included already merged branches:\n%s", said)
	}
	if n := strings.Count(said, shared); n != 1 {
		t.Errorf("shared tip appears %d times, want once:\n%s", n, said)
	}
	out.Reset()
	errs.Reset()
	child = gameIn(t, work, home, &out, &errs, "ready", "--all")
	if code := endedWith(t, child.Run()); code != exitOK ||
		!strings.Contains(out.String(), "refs/heads/included") ||
		!strings.Contains(out.String(), "refs/heads/local-only") ||
		!strings.Contains(out.String(), "already in RC") {
		t.Fatalf("ready --all exit %d: %s\n%s", code, &out, &errs)
	}
}

func TestReadyDoesNotCallLocalOnlyWorkNewOnOrigin(t *testing.T) {
	work, _ := readyFixture(t)
	gitAt(t, work, "push", "-q", "origin", "rc")
	gitAt(t, work, "checkout", "-q", "-b", "local-only")
	readyCommit(t, work, "private.txt", "private\n")
	gitAt(t, work, "checkout", "-q", "rc")
	var out, errs bytes.Buffer
	child := gameIn(t, work, t.TempDir(), &out, &errs, "ready")
	if code := endedWith(t, child.Run()); code != exitOK ||
		!strings.Contains(out.String(), "no origin branches have commits outside the RC") ||
		strings.Contains(out.String(), "refs/heads/local-only") {
		t.Fatalf("ready exit %d: %s\n%s", code, &out, &errs)
	}
}

func TestReadyWithoutBranchNeedsACheckedOutBranch(t *testing.T) {
	work, _ := readyFixture(t)
	gitAt(t, work, "checkout", "--detach")
	home := t.TempDir()
	var out, errs bytes.Buffer
	child := gameIn(t, work, home, &out, &errs, "ready")
	if code := endedWith(t, child.Run()); code == exitOK ||
		!strings.Contains(errs.String(), "check out a branch or name") {
		t.Fatalf("detached ready exit %d: %s\n%s", code, &out, &errs)
	}
	out.Reset()
	errs.Reset()
	child = gameIn(t, work, home, &out, &errs, "ready", "rc")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("named branch in detached checkout exit %d: %s\n%s", code, &out, &errs)
	}
}

func TestReadyOnUnbornRepositorySaysItNeedsABranch(t *testing.T) {
	work := filepath.Join(t.TempDir(), "unborn")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	gitAt(t, work, "init", "-q")
	var out, errs bytes.Buffer
	child := gameIn(t, work, t.TempDir(), &out, &errs, "ready")
	if code := endedWith(t, child.Run()); code == exitOK ||
		!strings.Contains(errs.String(), "current branch") {
		t.Fatalf("unborn ready exit %d: %s\n%s", code, &out, &errs)
	}
}

func TestReadyHelpAndDryRunExplainThePreview(t *testing.T) {
	work, _ := readyFixture(t)
	gitAt(t, work, "remote", "set-url", "origin", "/no-such-road")
	home := t.TempDir()
	var out, errs bytes.Buffer
	child := gameIn(t, work, home, &out, &errs, "ready", "--help")
	if code := endedWith(t, child.Run()); code != exitOK ||
		!strings.Contains(out.String(), "current or named branch") ||
		!strings.Contains(out.String(), "--all") {
		t.Fatalf("ready help exit %d: %s\n%s", code, &out, &errs)
	}
	out.Reset()
	errs.Reset()
	child = gameIn(t, work, home, &out, &errs, "ready", "--dry-run")
	if code := endedWith(t, child.Run()); code != exitOK ||
		!strings.Contains(out.String(), "game ready is already a preview") ||
		!strings.Contains(out.String(), "does not fetch origin") {
		t.Fatalf("ready dry-run exit %d: %s\n%s", code, &out, &errs)
	}
}
