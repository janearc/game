package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// snapshotOf is every file under these folders, by path and bytes, so a
// test can say that nothing was written, changed or removed.
func snapshotOf(t *testing.T, dirs ...string) string {
	t.Helper()
	var taken filesTaken
	for _, dir := range dirs {
		if err := filepath.WalkDir(dir, taken.visit); err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(taken.seen)
	return strings.Join(taken.seen, "\n")
}

// filesTaken is the files a walk has seen, each with its bytes.
type filesTaken struct{ seen []string }

// visit notes one file.
func (taken *filesTaken) visit(path string, entry fs.DirEntry,
	err error) error {
	if err != nil || entry.IsDir() {
		return err
	}
	body, err := os.ReadFile(path)
	taken.seen = append(taken.seen, fmt.Sprintf("%s=%q", path, body))
	return err
}

// treeOf is the folder that holds the clone, its roads and its hooks.
func treeOf(one repo.Repo) string { return filepath.Dir(one.Dir()) }

// dotLines is the dotfile for the project x with this dist.
func dotLines(dist string) []string {
	return append([]string{"author ada"}, block("x", "", dist)...)
}

// planningHere is the clone with a git that is a mock: the one read of
// the GitHub dist's main is expected and answered, the reads of the clone
// go through, and any push, tag or other call fails the test.
func planningHere(t *testing.T, one repo.Repo) repo.Repo {
	t.Helper()
	return repo.At(one.Dir(), planningRunner(t, githubDist, ""))
}

// planned runs the dry push and gives what it said and whether it went
// ahead.
func planned(t *testing.T, one repo.Repo, lines []string, ways pushWays,
) (said string, err error) {
	t.Helper()
	cfg := loadedAs(t, "x", lines, nil)
	driven, _ := consoleFor(false, "")
	var out bytes.Buffer
	err = releasePlan(one, cfg, "v1", ways, nil, into(driven, &out),
		testCommit, testBuilt)
	return out.String(), err
}

// a dry push to a local dist says what the push would do, and does none
// of it: nothing under the repository, its hooks or the dist changes.
func TestADryPushPrintsThePlanAndWritesNothing(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	hooks := gitAt(t, one.Dir(), "config", "core.hooksPath")
	if err := os.Remove(filepath.Join(hooks, "pre-push")); err != nil {
		t.Fatal(err)
	}
	before := snapshotOf(t, treeOf(one))
	said, err := planned(t, one, dotLines(dist), pushWays{})
	if err != nil {
		t.Fatalf("a push that would go ahead was refused: %v\n%s", err,
			said)
	}
	t.Logf("the plan:\n%s", said)
	commit := gitAt(t, one.Dir(), "rev-parse", "refs/game/release/v1")
	for _, want := range []string{
		"check: dist is " + dist + " (the only one)\n",
		"would: write the guard " + filepath.Join(hooks, "pre-push") + "\n",
		"check: this game can say which commit it is\n",
		"check: prepared release v1 is " + repo.Short(commit) + " ",
		"check: read dist's main: nothing there yet\n",
		"check: tag v1 is free here\n",
		"would: make the annotated tag v1 on " + repo.Short(commit) + "\n",
		"would: push plan (not executable): git push --atomic --force-with-lease=refs/heads/main: " +
			"--force-with-lease=refs/tags/v1: -- " + dist + " " + commit +
			":refs/heads/main GAME_TAG_OBJECT_ID:refs/tags/v1\n",
		"dry run: the push would go ahead\n",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the plan does not say %q:\n%s", want, said)
		}
	}
	if after := snapshotOf(t, treeOf(one)); after != before {
		t.Errorf("a dry push changed what is on disk")
	}
}

// with --pr the plan has the exact gh command, and nothing is asked of
// GitHub or of git beyond reading dist's main: the mocks fail the test on
// any other call.
func TestADryPushWithPrAsksNothingOfGithub(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	before := snapshotOf(t, treeOf(one))
	ways := pushWays{publish: true, pr: true}
	here := planningHere(t, one)
	said, err := planned(t, here, dotLines(githubDist), ways)
	if err != nil {
		t.Fatalf("refused: %v\n%s", err, said)
	}
	t.Logf("the plan:\n%s", said)
	pr := pullRequestOf("owner/repo", "x", "v1")
	for _, want := range []string{
		"check: GitHub repository owner/repo\n",
		"would: open the pull request: " + pr.byHand() + "\n",
		"would: pull request title: " + pr.title + "\n",
		"would: pull request body: " + pr.body + "\n",
		":refs/heads/release/v1 GAME_TAG_OBJECT_ID:refs/tags/v1\n",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the plan does not say %q:\n%s", want, said)
		}
	}
	if after := snapshotOf(t, treeOf(one)); after != before {
		t.Errorf("a dry push with --pr changed what is on disk")
	}
}

// the gh command the plan prints is made from the values the real push
// asks GitHub with: one mock GitHub expects those values, and the plan
// says them.
func TestThePrintedGhCommandIsWhatThePushAsks(t *testing.T) {
	one, bare, url := githubFixture(t)
	preparedAt(t, one, url)
	want := pullRequestOf("owner/repo", "x", "v1")
	ways := pushWays{publish: true, pr: true}
	said, err := planned(t, planningHere(t, one), dotLines(url), ways)
	if err != nil || !strings.Contains(said, "would: open the pull request: "+
		want.byHand()+"\n") {
		t.Fatalf("the plan: %v\n%s", err, said)
	}
	hub := hubFor(t)
	hub.EXPECT().OpenPullRequest(want).Return(ghURL, nil).Times(count.One)
	cfg := cfgFor(t, "ada", "", url)
	err = releasePushVia(one, cfg, "v1", ways, hub, io.Discard, testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	if refs := refsOn(t, bare); !strings.Contains(refs, "release/v1") {
		t.Errorf("the push did not reach the bare repository:\n%s", refs)
	}
}

// a dist that is not a path needs --publish; the plan says the refusal
// and goes on to report what it can.
func TestADryPushWithoutPublishSaysTheRefusalAndGoesOn(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	here := planningHere(t, one)
	said, err := planned(t, here, dotLines(githubDist), pushWays{})
	if err == nil {
		t.Fatalf("a push that would refuse went ahead:\n%s", said)
	}
	want := "check: refuses at publish: " + githubDist + " is not a path"
	if !strings.Contains(said, want) {
		t.Errorf("the plan does not say %q:\n%s", want, said)
	}
	if !strings.Contains(said, "check: tag v1 is free here\n") {
		t.Errorf("the plan stopped at the refusal:\n%s", said)
	}
	rows := strings.Split(strings.TrimSuffix(said, "\n"), "\n")
	last := rows[len(rows)-count.One] + "\n"
	if last != "dry run: the push would refuse at publish\n" {
		t.Errorf("the last line is %q", last)
	}
}

// a release that was never prepared is refused at that step.
func TestADryPushOfNothingPreparedRefuses(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	said, err := planned(t, one, dotLines(dist), pushWays{})
	if err == nil {
		t.Fatalf("an unprepared release would go ahead:\n%s", said)
	}
	if !strings.Contains(said, "check: refuses at prepared release: no "+
		"prepared release v1; run game release v1 first\n") ||
		!strings.Contains(said, "dry run: the push would refuse at "+
			"prepared release\n") {
		t.Errorf("the plan said:\n%s", said)
	}
}

// the hooks a push would run are listed with the environment each would
// get, and none is run.
func TestADryPushListsHooksAndRunsNone(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	marker := filepath.Join(t.TempDir(), "ran")
	lines := []string{"author ada", "var OUT " + marker}
	lines = append(lines, block("x", "", dist)...)
	lines = append(lines, `hook release :: echo ran >> "$OUT"`)
	said, err := planned(t, one, lines, pushWays{})
	if err != nil {
		t.Fatalf("refused: %v\n%s", err, said)
	}
	for _, want := range []string{
		`would: run the release hook (`, `): echo ran >> "$OUT"` + "\n",
		"OUT=" + marker, "release=v1", "dist=" + dist, "author=ada",
		"name=x", "verb=release",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the plan does not say %q:\n%s", want, said)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Errorf("a hook was run")
	}
}

// a pre-push hook that is not game's is told as it is, and left alone.
func TestADryPushTellsAForeignGuardAndLeavesItAlone(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	hooks := gitAt(t, one.Dir(), "config", "core.hooksPath")
	mine := filepath.Join(hooks, "pre-push")
	if err := os.WriteFile(mine, []byte("#!/bin/sh\nexit 0\n"),
		runnable); err != nil {
		t.Fatal(err)
	}
	before := snapshotOf(t, treeOf(one))
	said, err := planned(t, one, dotLines(dist), pushWays{})
	if err != nil || !strings.Contains(said, "check: "+mine+" is not game's, "+
		"so dist is not guarded\n") {
		t.Errorf("refused %v, said:\n%s", err, said)
	}
	if after := snapshotOf(t, treeOf(one)); after != before {
		t.Errorf("a dry push changed what is on disk")
	}
}

// --sign with no signing key is a refusal the plan reports; with one it
// says the key is set and never says the key.
func TestADryPushWithSignSaysAboutTheKey(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	none := filepath.Join(t.TempDir(), "none")
	t.Setenv("GIT_CONFIG_GLOBAL", none)
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	lines := dotLines(dist)
	said, err := planned(t, one, lines, pushWays{sign: true})
	if err == nil || !strings.Contains(said, "check: refuses at signing "+
		"key: --sign needs a signing key and git has none") {
		t.Errorf("no key: %v\n%s", err, said)
	}
	gitAt(t, one.Dir(), "config", "user.signingkey", "SECRETKEY")
	said, err = planned(t, one, lines, pushWays{sign: true})
	if err != nil || !strings.Contains(said, "check: signing key: set\n") ||
		strings.Contains(said, "SECRETKEY") ||
		!strings.Contains(said, "make the signed tag v1") {
		t.Errorf("a key: %v\n%s", err, said)
	}
}
