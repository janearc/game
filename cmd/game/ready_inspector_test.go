package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A ready view must not repeatedly run Git over the same immutable trees,
// but working-tree attributes can change while the view is being produced.
func TestReadyInspectorReusesTreesButChecksWorkingAttributesAgain(t *testing.T) {
	work, _ := readyFixture(t)
	common := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "-b", "first")
	readyCommit(t, work, "first.txt", "first\n")
	first := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "-b", "second", common)
	readyCommit(t, work, "second.txt", "second\n")
	second := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "rc")
	readyCommit(t, work, "rc.txt", "rc\n")
	base := gitAt(t, work, "rev-parse", "HEAD")

	here := repoAt(work)
	scratch, err := readyScratch(here)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(scratch) })
	if err := readyAttach(here, scratch); err != nil {
		t.Fatal(err)
	}
	check := newReadyInspector(here, scratch)
	git := check.git
	calls := map[string]int{}
	check.git = func(args ...string) (string, error) {
		calls[strings.Join(args, " ")]++
		return git(args...)
	}
	for _, tip := range []string{first, second} {
		if got := check.merge(base, tip); got != "clean" {
			t.Fatalf("merge preview: %s", got)
		}
	}
	for _, rev := range []string{base, common} {
		key := "ls-tree -r --name-only -z " + rev
		if calls[key] != 1 {
			t.Errorf("%s ran %d times, want once", key, calls[key])
		}
	}
	key := "diff --no-ext-diff --no-textconv --no-renames --name-only -z " + common + " " + base
	if calls[key] != 1 {
		t.Errorf("base diff ran %d times, want once", calls[key])
	}
	if err := os.WriteFile(filepath.Join(work, ".gitattributes"), []byte("* text\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// A subsequent branch preview must notice new attributes even if the
	// same directory was checked for the previous branch.
	if got := check.merge(base, first); got != "unknown: working-tree attributes may change the merge" {
		t.Fatalf("changed working-tree attributes: %s", got)
	}
}

// Batched Git output must give exactly the same classifications as the
// ordinary per-branch path, including conflicts and committed attributes.
func TestReadyBatchMatchesIndependentMergePreviews(t *testing.T) {
	work, _ := readyFixture(t)
	common := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "-b", "clean")
	readyCommit(t, work, "clean.txt", "clean\n")
	clean := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "-b", "conflict", common)
	readyCommit(t, work, "a.txt", "incoming\n")
	conflict := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "-b", "attributes", common)
	readyCommit(t, work, ".gitattributes", "*.txt merge=union\n")
	attributes := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "rc")
	readyCommit(t, work, "a.txt", "local\n")
	base := gitAt(t, work, "rev-parse", "HEAD")
	here := repoAt(work)
	scratch, err := readyScratch(here)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(scratch) })
	if err := readyAttach(here, scratch); err != nil {
		t.Fatal(err)
	}
	tips := []string{clean, conflict, attributes}
	ordinary := newReadyInspector(here, scratch)
	want := make(map[string]string)
	for _, tip := range tips {
		want[tip] = ordinary.merge(base, tip)
	}
	if want[clean] != "clean" || want[conflict] != `conflict: "a.txt"` ||
		want[attributes] != "unknown: committed attributes may change the merge" {
		t.Fatalf("ordinary results: %#v", want)
	}
	batch := newReadyInspector(here, scratch)
	batch.prepare(base, tips)
	if len(batch.merges) != len(tips) {
		t.Fatalf("batch results: %#v", batch.merges)
	}
	for _, tip := range tips {
		if got := batch.merge(base, tip); got != want[tip] {
			t.Errorf("tip %s: batch %q, ordinary %q", tip, got, want[tip])
		}
	}
}

// Old Git and malformed batch output must fall back to independent merges.
func TestReadyBatchFallsBackForUnsupportedOrMalformedOutput(t *testing.T) {
	work, _ := readyFixture(t)
	base := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "-b", "first")
	readyCommit(t, work, "first.txt", "first\n")
	first := gitAt(t, work, "rev-parse", "HEAD")
	gitAt(t, work, "checkout", "-q", "-b", "second", base)
	readyCommit(t, work, "second.txt", "second\n")
	second := gitAt(t, work, "rev-parse", "HEAD")
	here := repoAt(work)
	scratch, err := readyScratch(here)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(scratch) })
	if err := readyAttach(here, scratch); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{"", "1\x00bad-tree\x00\x00"} {
		check := newReadyInspector(here, scratch)
		check.batch = func(string, ...string) (string, error) { return output, nil }
		check.prepare(base, []string{first, second})
		if len(check.merges) != 0 {
			t.Fatal("accepted malformed batch output")
		}
		if got := check.merge(base, first); got != "clean" {
			t.Fatalf("fallback: %s", got)
		}
	}
	check := newReadyInspector(here, scratch)
	check.batch = func(string, ...string) (string, error) { return "", os.ErrNotExist }
	check.prepare(base, []string{first, second})
	if len(check.merges) != 0 || check.merge(base, first) != "clean" {
		t.Fatal("unsupported batch did not fall back")
	}
	// Exercise the actual subprocess output cap, then verify that its error
	// takes the same independent-preview fallback path as older Git.
	large := filepath.Join(work, "large-output")
	if err := os.WriteFile(large, make([]byte, 17<<20), 0600); err != nil {
		t.Fatal(err)
	}
	oid := gitAt(t, work, "hash-object", "-w", large)
	_, capErr := readyBatchGit(scratch, "", "cat-file", "blob", oid)
	if capErr == nil || !strings.Contains(capErr.Error(), "exceeded limit") {
		t.Fatalf("expected batch limit error, got %v", capErr)
	}
	check = newReadyInspector(here, scratch)
	check.batch = func(string, ...string) (string, error) { return "", capErr }
	check.prepare(base, []string{first, second})
	if len(check.merges) != 0 || check.merge(base, first) != "clean" {
		t.Fatal("oversized batch did not fall back")
	}
}

func TestReadyBatchOutputDrainsBeyondLimit(t *testing.T) {
	var out readyBatchOutput
	chunk := make([]byte, 1<<20)
	for i := 0; i < 17; i++ {
		n, err := out.Write(chunk)
		if err != nil || n != len(chunk) {
			t.Fatalf("write %d: got %d, %v", i, n, err)
		}
	}
	if !out.exceeded || out.buf.Len() != 16<<20 {
		t.Fatalf("exceeded=%v, length=%d", out.exceeded, out.buf.Len())
	}
}
