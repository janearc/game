package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// grown is a repository whose first commit holds a markdown file with an
// exclamation mark in it, and whose second adds another and leaves the
// first as it was.
func grown(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "x")
	work := gitTree(t, dir, map[string]string{"old.md": "old!\n"})
	commitFiles(t, work.Dir(), map[string]string{"new.md": "new!\n"})
	return work.Dir()
}

// lint --since lists the finding in the file changed since the revision
// and not the one in the file that did not change.
func TestLintSinceListsOnlyChangedFiles(t *testing.T) {
	t.Parallel()
	work := repoAt(grown(t))
	cfg := gamed(t, "lint exclaim")
	var out bytes.Buffer
	err := verbTo(t, "lint", lintVerb, work, cfg,
		[]string{"--since", "HEAD~1"}, &out)
	if err == nil || err.Error() != "lint: 1 to fix" {
		t.Errorf("--since: %v", err)
	}
	said := out.String()
	if !strings.Contains(said, "new.md:1") ||
		strings.Contains(said, "old.md") {
		t.Errorf("--since HEAD~1 said:\n%s", said)
	}
}

// anti-test: without --since lint reads every file, as it did, and a
// revision with nothing changed since it is clean.
func TestLintWithoutSinceReadsEveryFile(t *testing.T) {
	t.Parallel()
	work := repoAt(grown(t))
	cfg := gamed(t, "lint exclaim")
	var out bytes.Buffer
	err := verbTo(t, "lint", lintVerb, work, cfg, nil, &out)
	if err == nil || err.Error() != "lint: 2 to fix" {
		t.Errorf("no --since: %v", err)
	}
	if !strings.Contains(out.String(), "new.md:1") ||
		!strings.Contains(out.String(), "old.md:1") {
		t.Errorf("no --since said:\n%s", out.String())
	}
	out.Reset()
	err = verbTo(t, "lint", lintVerb, work, cfg,
		[]string{"--since", "HEAD"}, &out)
	if err != nil || out.String() != "lint: clean\n" {
		t.Errorf("--since HEAD: %v, said %q", err, out.String())
	}
}

// a revision that is not one is refused, naming it, for each verb that
// takes --since, and nothing is said but the refusal.
func TestSinceRefusesARevisionThatIsNotOne(t *testing.T) {
	t.Parallel()
	work := repoAt(grown(t))
	for _, each := range []struct {
		name string
		do   verb
	}{{"lint", lintVerb}, {"sweep", sweepVerb}} {
		for _, rev := range []string{"no-such-rev", "-x"} {
			var out bytes.Buffer
			err := verbTo(t, each.name, each.do, work,
				gamed(t, "lint exclaim"), []string{"--since=" + rev}, &out)
			if err == nil || !strings.Contains(err.Error(),
				`"`+rev+`"`) || out.Len() != 0 {
				t.Errorf("%s --since=%s: %v, said %q", each.name, rev,
					err, out.String())
			}
		}
	}
}

// sweep --since reads only the files added or modified between the
// revision and the one swept, with the same words and the same output.
// swept's second commit adds the only file whose hit is in range of
// HEAD~2 to HEAD~1.
func TestSweepSinceReadsOnlyChangedFiles(t *testing.T) {
	t.Parallel()
	work := repoAt(swept(t))
	var out bytes.Buffer
	err := verbTo(t, "sweep", sweepVerb, work, blankConfig(),
		[]string{"--since", "HEAD~2", "HEAD~1"}, &out)
	if err == nil || err.Error() != "1 hit(s)" ||
		!strings.Contains(out.String(), " in b.txt\n") ||
		strings.Contains(out.String(), "a.txt") {
		t.Errorf("HEAD~2 to HEAD~1: %v, said %q", err, out.String())
	}
}

// a file taken out since the revision is not swept, and the exclusions
// apply to the files that were changed.
func TestSweepSinceLeavesOutDeletedAndExcludedFiles(t *testing.T) {
	t.Parallel()
	work := repoAt(swept(t))
	var out bytes.Buffer
	err := verbTo(t, "sweep", sweepVerb, work, blankConfig(),
		[]string{"--since", "HEAD~1"}, &out)
	if err != nil || out.String() != "sweep: HEAD is clean\n" {
		t.Errorf("deleted: %v, said %q", err, out.String())
	}
	out.Reset()
	err = verbTo(t, "sweep", sweepVerb, work, gamed(t, "exclude b.txt"),
		[]string{"--since", "HEAD~2", "HEAD~1"}, &out)
	if err != nil || out.String() != "sweep: HEAD~1 is clean\n" {
		t.Errorf("excluded: %v, said %q", err, out.String())
	}
}

// anti-test: sweep without --since sweeps the whole tree at the
// revision, as it did.
func TestSweepWithoutSinceSweepsTheWholeTree(t *testing.T) {
	t.Parallel()
	work := repoAt(swept(t))
	var out bytes.Buffer
	err := verbTo(t, "sweep", sweepVerb, work, blankConfig(),
		[]string{"HEAD~1"}, &out)
	if err == nil || err.Error() != "2 hit(s)" ||
		!strings.Contains(out.String(), " in a.txt\n") ||
		!strings.Contains(out.String(), " in b.txt\n") {
		t.Errorf("HEAD~1: %v, said %q", err, out.String())
	}
}
