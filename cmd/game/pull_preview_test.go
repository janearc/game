package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A preview reads the selected road, not origin, without writing any
// local refs, index, FETCH_HEAD, or tracked files.
func TestPullPreviewShowsPinnedDivergenceWithoutChangingTheCheckout(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	commitFile(t, one, "mine.txt", "mine\n", "mine")
	local := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	commitFile(t, two, "theirs.txt", "theirs\n", "theirs")
	gitAt(t, two.Dir(), "push", road, "work")
	remote := gitAt(t, two.Dir(), "rev-parse", "HEAD")
	gitAt(t, one.Dir(), "remote", "set-url", "origin", filepath.Join(t.TempDir(), "wrong.git"))
	refs := gitAt(t, one.Dir(), "for-each-ref", "--format=%(refname) %(objectname)")
	index, err := os.ReadFile(one.Path(".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	fetchBefore, fetchErr := os.ReadFile(one.Path(".git", "FETCH_HEAD"))
	var out bytes.Buffer
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"local work " + local,
		"road work " + remote,
		"local ahead 1; road ahead 1",
		"pull preview: clean",
		"game pull merge --expect " + remote + " --expect-head " + local,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
	if got := gitAt(t, one.Dir(), "for-each-ref", "--format=%(refname) %(objectname)"); got != refs {
		t.Errorf("refs changed from %q to %q", refs, got)
	}
	if got, err := os.ReadFile(one.Path(".git", "index")); err != nil || !bytes.Equal(got, index) {
		t.Errorf("index changed: %v", err)
	}
	gotFetch, gotFetchErr := os.ReadFile(one.Path(".git", "FETCH_HEAD"))
	if (fetchErr == nil) != (gotFetchErr == nil) ||
		!bytes.Equal(gotFetch, fetchBefore) {
		t.Errorf("FETCH_HEAD changed: %v", gotFetchErr)
	}
	if got := gitAt(t, one.Dir(), "status", "--porcelain"); got != "" {
		t.Errorf("checkout changed: %s", got)
	}
}

func TestPullPreviewReportsConflictPaths(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	commitFile(t, one, "a.txt", "mine\n", "mine")
	commitFile(t, two, "a.txt", "theirs\n", "theirs")
	gitAt(t, two.Dir(), "push", road, "work")
	var out bytes.Buffer
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `conflict: "a.txt"`) {
		t.Fatalf("no conflict path in:\n%s", out.String())
	}
	if got := gitAt(t, one.Dir(), "diff", "--name-only", "--diff-filter=U"); got != "" {
		t.Fatalf("preview created a merge conflict: %s", got)
	}
}

func TestPullPreviewShowsFastForwardAndUpToDate(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	var out bytes.Buffer
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "already contains the road") {
		t.Fatalf("up-to-date preview: %s", out.String())
	}
	commitFile(t, two, "new.txt", "new\n", "new")
	gitAt(t, two.Dir(), "push", road, "work")
	out.Reset()
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "local ahead 0; road ahead 1") ||
		!strings.Contains(out.String(), "fast-forward available") {
		t.Fatalf("fast-forward preview: %s", out.String())
	}
}

func TestPullPreviewDoesNotRunCustomMergeDrivers(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	commitFile(t, one, "mine.txt", "mine\n", "mine")
	commitFile(t, two, "theirs.txt", "theirs\n", "theirs")
	gitAt(t, two.Dir(), "push", road, "work")
	marker := filepath.Join(t.TempDir(), "driver-ran")
	gitAt(t, one.Dir(), "config", "merge.evil.driver", "touch "+marker)
	var out bytes.Buffer
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "unknown: custom merge") {
		t.Fatalf("custom merge preview: %s", out.String())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("custom merge driver ran: %v", err)
	}
}

func TestPullPreviewRejectsDirtyAndDetachedCheckouts(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	if err := os.WriteFile(one.Path("untracked"), []byte("work"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &bytes.Buffer{}); err == nil {
		t.Error("accepted a dirty checkout")
	}
	if err := os.Remove(one.Path("untracked")); err != nil {
		t.Fatal(err)
	}
	gitAt(t, one.Dir(), "checkout", "--detach")
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &bytes.Buffer{}); err == nil {
		t.Error("accepted detached HEAD")
	}
}

func TestPullPreviewSaysUnknownForCommittedAttributes(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	commitFile(t, one, ".gitattributes", "*.txt merge=custom\n", "attributes")
	commitFile(t, two, "road.txt", "road\n", "road")
	gitAt(t, two.Dir(), "push", road, "work")
	var out bytes.Buffer
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "unknown:") ||
		!strings.Contains(out.String(), "attributes") {
		t.Fatalf("attributes did not make preview unknown: %s", out.String())
	}
}

func TestPullPreviewRejectsShallowHistory(t *testing.T) {
	_, two, road, _ := stickyFixture(t)
	commitFile(t, two, "second.txt", "second\n", "second")
	gitAt(t, two.Dir(), "push", road, "work")
	dir := filepath.Join(t.TempDir(), "shallow")
	gitAt(t, t.TempDir(), "clone", "-q", "--depth", "1", "-b", "work",
		"file://"+road, dir)
	var out bytes.Buffer
	err := previewRoadMerge(repoAt(dir), cfgFor(t, "", road, ""), &out)
	if err == nil || !strings.Contains(err.Error(), "shallow") {
		t.Fatalf("accepted shallow history: %v; %s", err, out.String())
	}
}

func TestPullPreviewRejectsCustomIndex(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "index"))
	if err := previewRoadMerge(one, cfgFor(t, "", road, ""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "custom Git index") {
		t.Fatalf("accepted custom index: %v", err)
	}
}
