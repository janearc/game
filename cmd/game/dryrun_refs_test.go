package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// distSha is a commit id a mock dist answers with. no such object exists.
const distSha = "1111111111111111111111111111111111111111"

// errDistDown is the error a mock dist gives when it cannot be read.
var errDistDown = errors.New("the dist said no")

// planningSays is the clone with a git that is a mock: the one read of
// the GitHub dist is answered with out, as ls-remote would print it.
func planningSays(t *testing.T, one repo.Repo, out string) repo.Repo {
	t.Helper()
	return repo.At(one.Dir(), planningRunner(t, githubDist, out))
}

// planningFails is the clone with a mock git whose one read of the GitHub
// dist fails.
func planningFails(t *testing.T, one repo.Repo) repo.Repo {
	t.Helper()
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		isLsRemote{url: githubDist}).Return("", errDistDown).
		Times(count.One)
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		readsLocally{}).DoAndReturn(localRun{}.run).AnyTimes()
	return repo.At(one.Dir(), mock)
}

// planningSilent is the clone with a mock git that is not expected to
// read any dist: a read of one fails the test.
func planningSilent(t *testing.T, one repo.Repo) repo.Repo {
	t.Helper()
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		readsLocally{}).DoAndReturn(localRun{}.run).AnyTimes()
	return repo.At(one.Dir(), mock)
}

// endOf is the final line of what a plan said, with its newline.
func endOf(said string) string {
	rows := strings.Split(strings.TrimSuffix(said, "\n"), "\n")
	return rows[len(rows)-count.One] + "\n"
}

// ahead is whether the first text comes ahead of the second in said, and
// both are there.
func ahead(said, first, second string) bool {
	at, later := strings.Index(said, first), strings.Index(said, second)
	return at >= count.First && later > at
}

// a dist that already holds the tag is a refusal of the plan, with what
// is there and what to do, as the real push gives.
func TestADryPushRefusesATagDistAlreadyHas(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	there := distSha + "\trefs/tags/v1\n"
	here := planningSays(t, one, there)
	said, err := planned(t, here, dotLines(githubDist),
		pushWays{publish: true})
	if err == nil {
		t.Fatalf("a tag dist has went ahead:\n%s", said)
	}
	want := "check: refuses at dist's refs: dist already has the tag v1 " +
		"(at 1111111)"
	if !strings.Contains(said, want) ||
		endOf(said) != "dry run: the push would refuse at "+
			"dist's refs\n" {
		t.Errorf("the plan said:\n%s", said)
	}
}

// with --pr a release branch on dist is the same refusal.
func TestADryPushWithPrRefusesABranchDistAlreadyHas(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	there := distSha + "\trefs/heads/release/v1\n"
	here := planningSays(t, one, there)
	said, err := planned(t, here, dotLines(githubDist),
		pushWays{publish: true, pr: true})
	want := "check: refuses at dist's refs: dist already has the " +
		"branch release/v1 (at 1111111)"
	if err == nil || !strings.Contains(said, want) {
		t.Errorf("went ahead %v, said:\n%s", err, said)
	}
}

// the branch is only the push's with --pr: without it a branch of that
// name on dist is not read and not a refusal.
func TestADryPushWithoutPrIgnoresAReleaseBranch(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	there := distSha + "\trefs/heads/release/v1\n"
	said, err := planned(t, planningSays(t, one, there),
		dotLines(githubDist), pushWays{publish: true})
	if err != nil || strings.Contains(said, "release/v1") {
		t.Errorf("refused %v, said:\n%s", err, said)
	}
}

// a dist with neither says so as a check, with and without --pr, and the
// plan goes ahead.
func TestADryPushSaysDistHasNeitherTagNorBranch(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	said, err := planned(t, planningSays(t, one, ""), dotLines(githubDist),
		pushWays{publish: true})
	if err != nil || !strings.Contains(said,
		"check: dist has no tag v1\n") {
		t.Errorf("without --pr: %v\n%s", err, said)
	}
	said, err = planned(t, planningSays(t, one, ""), dotLines(githubDist),
		pushWays{publish: true, pr: true})
	if err != nil || !strings.Contains(said,
		"check: dist has no tag v1 and no branch release/v1\n") {
		t.Errorf("with --pr: %v\n%s", err, said)
	}
}

// the real push says the same refusal, in plain words, before it makes
// a tag: nothing is sent, no tag is left here, and gh is not asked.
func TestAPushRefusesATagDistAlreadyHasBeforeMakingOne(t *testing.T) {
	one, two, _, bare := stickyFixture(t)
	gitAt(t, two.Dir(), "push", "-q", bare, "HEAD:refs/tags/v1")
	here := repo.At(one.Dir(), translatedRunner(t, githubDist, bare))
	preparedAt(t, here, githubDist)
	cfg := cfgFor(t, "ada", "", githubDist)
	err := releasePushVia(here, cfg, "v1", pushWays{publish: true},
		hubFor(t), &bytes.Buffer{}, testCommit, testBuilt)
	if err == nil || !strings.Contains(err.Error(),
		"dist already has the tag v1") ||
		!strings.Contains(err.Error(), "push again") {
		t.Fatalf("the push said: %v", err)
	}
	if refs := refsOn(t, bare); refs != "refs/tags/v1" {
		t.Errorf("dist holds:\n%s", refs)
	}
	if tags := gitAt(t, one.Dir(), "tag", "-l"); tags != "" {
		t.Errorf("a tag was made here: %q", tags)
	}
}

// and the real push with --pr refuses a release branch dist holds.
func TestAPrPushRefusesABranchDistAlreadyHas(t *testing.T) {
	one, two, _, bare := stickyFixture(t)
	gitAt(t, two.Dir(), "push", "-q", bare, "HEAD:refs/heads/release/v1")
	here := repo.At(one.Dir(), translatedRunner(t, githubDist, bare))
	preparedAt(t, here, githubDist)
	cfg := cfgFor(t, "ada", "", githubDist)
	err := releasePushVia(here, cfg, "v1", pushWays{publish: true, pr: true},
		hubFor(t), &bytes.Buffer{}, testCommit, testBuilt)
	if err == nil || !strings.Contains(err.Error(),
		"dist already has the branch release/v1") {
		t.Fatalf("the push said: %v", err)
	}
	if tags := gitAt(t, one.Dir(), "tag", "-l"); tags != "" {
		t.Errorf("a tag was made here: %q", tags)
	}
}

// a dist that cannot be read is a refusal at that step; the plan goes on
// and does not claim to know dist's tag.
func TestADryPushOfAnUnreadableDistRefusesAndGoesOn(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	said, err := planned(t, planningFails(t, one), dotLines(githubDist),
		pushWays{publish: true})
	if err == nil {
		t.Fatalf("an unavailable dist went ahead:\n%s", said)
	}
	refusal := "check: refuses at read dist: " + errDistDown.Error() + "\n"
	if !ahead(said, "check: prepared release v1", refusal) ||
		!ahead(said, refusal, "check: tag v1 is free here\n") ||
		!ahead(said, "check: tag v1 is free here\n",
			"would: push plan (not executable): git push --atomic") {
		t.Errorf("the plan said:\n%s", said)
	}
	if strings.Contains(said, "dist's refs in one read") ||
		strings.Contains(said, "dist has no tag") ||
		!strings.Contains(said, "config; dist could not be read; it "+
			"wrote nothing\n") ||
		endOf(said) != "dry run: the push would refuse at read dist\n" {
		t.Errorf("the plan claims more than it read:\n%s", said)
	}
}

// a claimed tree is refused at the stuck step, ahead of dist, and the
// plan goes on.
func TestADryPushOfAStuckTreeRefusesAtStuckAndGoesOn(t *testing.T) {
	one, _, road, local := stickyFixture(t)
	preparedAt(t, one, local)
	if err := stick(one, cfgFor(t, "ada", road, ""), quiet); err != nil {
		t.Fatal(err)
	}
	lines := append([]string{"author ada"}, block("x", road, local)...)
	said, err := planned(t, one, lines, pushWays{})
	refusal := "check: refuses at stuck: stuck: unstick first"
	if err == nil || !strings.Contains(said, refusal) ||
		!ahead(said, refusal, "check: dist is "+local) ||
		!ahead(said, refusal, "check: tag v1 is free here\n") ||
		endOf(said) != "dry run: the push would refuse at stuck\n" {
		t.Errorf("went ahead %v, said:\n%s", err, said)
	}
}

// a dist whose main is not the one the release was cut on is refused at
// that step, after dist's main is read and before the tag.
func TestADryPushOfAMovedMainRefusesAtDistsMain(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	there := distSha + "\trefs/heads/main\n"
	said, err := planned(t, planningSays(t, one, there),
		dotLines(githubDist), pushWays{publish: true})
	refusal := "check: refuses at dist's main: dist's main moved since v1"
	read := "check: read dist's main: 1111111\n"
	if err == nil || !ahead(said, read, refusal) ||
		!ahead(said, refusal, "check: tag v1 is free here\n") ||
		endOf(said) != "dry run: the push would refuse at "+
			"dist's main\n" {
		t.Errorf("went ahead %v, said:\n%s", err, said)
	}
}

// a tag this repository already has is a refusal at the tag step, which
// follows the reads of dist.
func TestADryPushOfATagAlreadyHereRefusesAtTheTag(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	gitAt(t, one.Dir(), "tag", "v1")
	said, err := planned(t, one, dotLines(local), pushWays{})
	refusal := "check: refuses at tag: tag v1 is already in this repository"
	if err == nil || !ahead(said, "check: read dist's main", refusal) ||
		!ahead(said, refusal, "would: make the annotated tag") ||
		endOf(said) != "dry run: the push would refuse at tag\n" {
		t.Errorf("went ahead %v, said:\n%s", err, said)
	}
}

// dist's main already holding the release: the push sends the tag alone,
// and the plan says so.
func TestADryPushOfAMainThatHoldsTheReleaseSendsOnlyTheTag(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	commit := gitAt(t, one.Dir(), "rev-parse", "refs/game/release/v1")
	there := commit + "\trefs/heads/main\n"
	here := planningSays(t, one, there)
	said, err := planned(t, here, dotLines(githubDist),
		pushWays{publish: true})
	pushes := "git push --atomic --force-with-lease=refs/tags/v1: -- " +
		githubDist + " GAME_TAG_OBJECT_ID:refs/tags/v1\n"
	if err != nil || !strings.Contains(said, "check: dist's main already "+
		"holds "+repo.Short(commit)+", so no main would be pushed\n") ||
		!strings.Contains(said, "would: push plan (not executable): "+pushes) {
		t.Errorf("refused %v, said:\n%s", err, said)
	}
}

// with --pr the same main leaves nothing to push and no pull request to
// open, and the plan says both.
func TestADryPushWithPrOfAMainThatHoldsTheReleaseDoesNothing(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	commit := gitAt(t, one.Dir(), "rev-parse", "refs/game/release/v1")
	there := commit + "\trefs/heads/main\n"
	here := planningSays(t, one, there)
	said, err := planned(t, here, dotLines(githubDist),
		pushWays{publish: true, pr: true})
	if err != nil || !strings.Contains(said, "would: nothing: dist's "+
		"main holds it, so no branch\n") ||
		!strings.Contains(said, "would: open no pull request: dist's "+
			"main holds the release\n") ||
		strings.Contains(said, "would: push plan (not executable): git push") ||
		strings.Contains(said, "open the pull request") {
		t.Errorf("refused %v, said:\n%s", err, said)
	}
}

// with no dist the plan refuses at dist, says the rest cannot be known,
// and reads no dist: the mock fails the test on a read of one.
func TestADryPushWithNoDistRefusesAtDistAndReadsNone(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	lines := append([]string{"author ada"}, block("x", "", "")...)
	said, err := planned(t, planningSilent(t, one), lines, pushWays{})
	if err == nil || !strings.Contains(said, "check: refuses at dist: ") ||
		!strings.Contains(said, "check: the rest cannot be known without "+
			"a dist\n") ||
		strings.Contains(said, "prepared release") ||
		endOf(said) != "dry run: the push would refuse at dist\n" {
		t.Errorf("went ahead %v, said:\n%s", err, said)
	}
	if !strings.Contains(said, "dist was not read") {
		t.Errorf("the closing line claims a read of dist:\n%s", said)
	}
}

// a pre-push hook of game's that says something else is told as a
// rewrite, and left as it is.
func TestADryPushTellsAGuardItWouldRewriteAndLeavesIt(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	hooks := gitAt(t, one.Dir(), "config", "core.hooksPath")
	mine := filepath.Join(hooks, "pre-push")
	old := "#!/bin/sh\n" + hookMark + ". an older one.\nexit 0\n"
	if err := os.WriteFile(mine, []byte(old), runnable); err != nil {
		t.Fatal(err)
	}
	said, err := planned(t, one, dotLines(dist), pushWays{})
	kept, _ := os.ReadFile(mine)
	if err != nil || !strings.Contains(said,
		"would: rewrite the guard "+mine+"\n") || string(kept) != old {
		t.Errorf("refused %v, said:\n%s\nthe hook is now:\n%s", err, said,
			kept)
	}
}

// a guard of game's that already says the same is told as a check.
func TestADryPushTellsAGuardThatAlreadySaysTheSame(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	hooks := gitAt(t, one.Dir(), "config", "core.hooksPath")
	mine := filepath.Join(hooks, "pre-push")
	script := []byte(guardScript(dist))
	if err := os.WriteFile(mine, script, runnable); err != nil {
		t.Fatal(err)
	}
	said, err := planned(t, one, dotLines(dist), pushWays{})
	if err != nil || !strings.Contains(said, "check: the guard "+mine+
		" is already game's and says the same\n") {
		t.Errorf("refused %v, said:\n%s", err, said)
	}
}

// every plan ends with what it read, then the verdict: the repository's
// refs and config, dist's refs in one read, and nothing written.
func TestADryPushClosesWithWhatItRead(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	said, err := planned(t, planningSays(t, one, ""), dotLines(githubDist),
		pushWays{publish: true})
	rows := strings.Split(strings.TrimSuffix(said, "\n"), "\n")
	closing := rows[len(rows)-count.Next(count.One)]
	want := "check: this plan read this repository's refs and config, " +
		"and dist's refs in one read; it wrote nothing"
	if err != nil || closing != want {
		t.Errorf("refused %v, the closing line is %q", err, closing)
	}
}

// the plan names how dist was chosen in choose's order: the variable
// first, even when there is one dist, then the only one, then the default.
func TestADryPushNamesHowDistWasChosenInChoosesOrder(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	said, _ := planned(t, one, dotLines(dist), pushWays{})
	if !strings.Contains(said, "(the only one)") {
		t.Errorf("one dist, no variable:\n%s", said)
	}
	t.Setenv(distKind.env, dist)
	said, _ = planned(t, one, dotLines(dist), pushWays{})
	if !strings.Contains(said, "(chosen by "+distKind.env+")") ||
		strings.Contains(said, "the only one") {
		t.Errorf("one dist, the variable set:\n%s", said)
	}
}

// with several dists the variable still comes before the default, and the
// default before a terminal.
func TestHowChosenFollowsChoosesOrderWithSeveralDists(t *testing.T) {
	_, _, dists := manyFixture(t)
	roads := []string{"road.git", "road2.git"}
	marked := defaultedConfig(t, roads, dists, "", dists[count.One])
	if got := howChosen(marked); got != "the default" {
		t.Errorf("with a default: %q", got)
	}
	bare := defaultedConfig(t, roads, dists, "", "")
	if got := howChosen(bare); got != "chosen on the terminal" {
		t.Errorf("with none: %q", got)
	}
	t.Setenv(distKind.env, dists[count.First])
	if got := howChosen(marked); got != "chosen by "+distKind.env {
		t.Errorf("with the variable: %q", got)
	}
}

// guardScript is the pre-push hook that refuses a push to dist unless it
// carries the release push's mark.
func guardScript(dist string) string {
	return guardScriptTargets(dist, []string{dist})
}
