package main

import (
	"bytes"
	"github.com/janearc/game/internal/repo"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readyFixture is a checkout and an origin entirely on this machine.
func readyFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	origin := filepath.Join(root, "origin.git")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	gitAt(t, root, "init", "--bare", "-q", origin)
	gitAt(t, work, "init", "-q")
	gitAt(t, work, "config", "user.name", "Test")
	gitAt(t, work, "config", "user.email", "test@example.invalid")
	gitAt(t, work, "checkout", "-q", "-b", "rc")
	readyFile(t, work, "a.txt", "first\n")
	gitAt(t, work, "add", "a.txt")
	gitAt(t, work, "commit", "-q", "-m", "first")
	gitAt(t, work, "remote", "add", "origin", "../origin.git")
	return work, origin
}
func readyFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func readyCommit(t *testing.T, dir, name, body string) {
	t.Helper()
	readyFile(t, dir, name, body)
	gitAt(t, dir, "add", name)
	gitAt(t, dir, "commit", "-q", "-m", name)
}

func TestReadyFetchesOriginAndShowsEveryBranchInAncestry(t *testing.T) {
	work, origin := readyFixture(t)
	gitAt(t, work, "branch", "conflict")
	readyCommit(t, work, "a.txt", "rc\n")
	gitAt(t, work, "checkout", "-q", "-b", "feature-bar")
	readyCommit(t, work, "bar.txt", "bar\n")
	bar := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "-b", "feature-foo")
	readyCommit(t, work, "foo.txt", "foo\n")
	foo := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "push", "-q", "origin", "feature-bar", "feature-foo")
	gitAt(t, work, "checkout", "-q", "conflict")
	readyCommit(t, work, "a.txt", "conflict\n")
	conflict := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "rc")
	gitAt(t, work, "branch", "-D", "feature-bar", "feature-foo")
	readyFile(t, work, "dirty.txt", "leave me\n")
	before := gitAt(t, work, "status", "--porcelain")
	refs := gitAt(t, work, "for-each-ref", "--format=%(refname) %(objectname)")
	remoteRefs := gitAt(t, origin, "for-each-ref", "--format=%(refname) %(objectname)")
	var out bytes.Buffer
	if err := ready(repoAt(work), "rc", &out); err != nil {
		t.Fatal(err)
	}
	said := out.String()
	for _, want := range []string{"refs/remotes/origin/feature-foo (no local branch of this name) " + foo + ": clean", "  refs/remotes/origin/feature-bar (no local branch of this name) " + bar + ": clean", "refs/heads/conflict " + conflict + `: conflict: "a.txt"`, "already in RC", "independently"} {
		if !strings.Contains(said, want) {
			t.Errorf("missing %q in:\n%s", want, said)
		}
	}
	if got := gitAt(t, work, "status", "--porcelain"); got != before {
		t.Errorf("status changed: %q to %q", before, got)
	}
	if got := gitAt(t, work, "for-each-ref", "--format=%(refname) %(objectname)"); got != refs {
		t.Errorf("local refs changed: %q", got)
	}
	if got := gitAt(t, origin, "for-each-ref", "--format=%(refname) %(objectname)"); got != remoteRefs {
		t.Errorf("origin changed: %q", got)
	}
}

func TestReadyNeverRunsCustomMergeDrivers(t *testing.T) {
	work, _ := readyFixture(t)
	gitAt(t, work, "checkout", "-q", "-b", "feature")
	readyCommit(t, work, "feature.txt", "feature\n")
	gitAt(t, work, "checkout", "-q", "rc")
	marker := filepath.Join(t.TempDir(), "ran")
	gitAt(t, work, "config", "merge.evil.driver", "touch "+marker)
	var out bytes.Buffer
	if err := ready(repoAt(work), "rc", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "unknown: custom merge") {
		t.Errorf("said %s", out.String())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("driver ran: %v", err)
	}
}

func TestReadyRefusesUnreachableOriginAndRevisionExpressions(t *testing.T) {
	work, _ := readyFixture(t)
	for _, name := range []string{"rc~1", "rc^", "rc@{1}"} {
		if err := ready(repoAt(work), name, &bytes.Buffer{}); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	gitAt(t, work, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing"))
	if err := ready(repoAt(work), "rc", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Errorf("unreachable origin: %v", err)
	}
}

func TestReadyShowsAliasesAndDiamondContainment(t *testing.T) {
	work, _ := readyFixture(t)
	gitAt(t, work, "checkout", "-q", "-b", "common")
	readyCommit(t, work, "common.txt", "common\n")
	common := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "branch", "same")
	gitAt(t, work, "checkout", "-q", "-b", "left")
	readyCommit(t, work, "left.txt", "left\n")
	gitAt(t, work, "checkout", "-q", "common")
	gitAt(t, work, "checkout", "-q", "-b", "right")
	readyCommit(t, work, "right.txt", "right\n")
	gitAt(t, work, "checkout", "-q", "left")
	gitAt(t, work, "checkout", "-q", "-b", "both")
	gitAt(t, work, "merge", "-q", "--no-edit", "right")
	gitAt(t, work, "push", "-q", "origin", "both", "common")
	gitAt(t, work, "checkout", "-q", "rc")
	var out bytes.Buffer
	if err := ready(repoAt(work), "rc", &out); err != nil {
		t.Fatal(err)
	}
	said := out.String()
	for _, want := range []string{"refs/heads/common, refs/heads/same, refs/remotes/origin/common " + common, "also shown above", "refs/heads/left", "refs/heads/right", "refs/heads/both"} {
		if !strings.Contains(said, want) {
			t.Errorf("missing %q in:\n%s", want, said)
		}
	}
}

func TestReadyRefusesMissingObjectsAndShallowOrigin(t *testing.T) {
	t.Run("missing object", func(t *testing.T) {
		work, _ := readyFixture(t)
		path := filepath.Join(work, ".git", "refs", "heads", "missing")
		if err := os.WriteFile(path, []byte(strings.Repeat("1", 40)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := ready(repoAt(work), "rc", &out); err == nil || !strings.Contains(err.Error(), "unknown") {
			t.Errorf("missing object: %v; %s", err, out.String())
		}
	})
	t.Run("shallow origin", func(t *testing.T) {
		work, origin := readyFixture(t)
		readyCommit(t, work, "second.txt", "second\n")
		gitAt(t, work, "push", "-q", "origin", "rc")
		shallow := filepath.Join(t.TempDir(), "shallow.git")
		gitAt(t, work, "clone", "-q", "--bare", "--depth=1", "--branch", "rc", "file://"+origin, shallow)
		gitAt(t, work, "remote", "set-url", "origin", shallow)
		var out bytes.Buffer
		if err := ready(repoAt(work), "rc", &out); err == nil || !strings.Contains(err.Error(), "shallow") {
			t.Errorf("shallow origin: %v; %s", err, out.String())
		}
	})
}

func TestReadySeesAttributesStagedButMissingFromWorktree(t *testing.T) {
	work, _ := readyFixture(t)
	gitAt(t, work, "checkout", "-q", "-b", "feature")
	readyCommit(t, work, "feature.txt", "feature\n")
	gitAt(t, work, "checkout", "-q", "rc")
	readyFile(t, work, ".gitattributes", "*.txt merge=union\n")
	gitAt(t, work, "add", ".gitattributes")
	if err := os.Remove(filepath.Join(work, ".gitattributes")); err != nil {
		t.Fatal(err)
	}
	before := gitAt(t, work, "status", "--porcelain")
	var out bytes.Buffer
	if err := ready(repoAt(work), "rc", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "unknown: index attributes") {
		t.Errorf("said %s", out.String())
	}
	if got := gitAt(t, work, "status", "--porcelain"); got != before {
		t.Errorf("index or worktree changed: %q to %q", before, got)
	}
}

// ready fetches origin into a disposable bare repository, never this checkout.
func ready(here repo.Repo, base string, out io.Writer) error {
	return readyAsked(here, base, true, out)
}
