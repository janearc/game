package release_test

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
)

// planCommand is the git push the plan says it would make, or empty.
func planCommand(plan release.Plan) string {
	for _, line := range plan.Lines() {
		_, command, found := strings.Cut(line.String(), "would: push plan (not executable): git ")
		if found && strings.HasPrefix(command, "push") {
			return command
		}
	}
	return ""
}

// sentAsPlanned matches a private tag object whose ID is not yet known
// when the plan is printed.
func sentAsPlanned(log, plan string) bool {
	before, after, found := strings.Cut(plan, "GAME_TAG_OBJECT_ID")
	if !found {
		return strings.Contains(log, plan)
	}
	at := strings.Index(log, before)
	if at < 0 {
		return false
	}
	tail := log[at+len(before):]
	object, rest, found := strings.Cut(tail, after)
	_, err := hex.DecodeString(object)
	return found && (len(object) == 40 || len(object) == 64) &&
		err == nil && rest != ""
}

// the plan's push is the real push's: the same words reach git, for a
// push to main, for one to a branch, and for one main already holds.
func TestThePlanNamesTheRealPush(t *testing.T) {
	tree, dist, options := preparedRelease(t)
	pushes := recordingGit(t)
	plan := release.Planned(tree, options)
	want := planCommand(plan)
	if !strings.HasPrefix(want, "push --atomic --force-with-lease=") ||
		!strings.Contains(want, " -- "+dist+" ") ||
		!strings.Contains(want, ":refs/heads/main GAME_TAG_OBJECT_ID:refs/tags/v1") {
		t.Fatalf("the plan's push is %q", want)
	}
	if strings.Contains(pushes(), "push --atomic") {
		t.Fatalf("planning pushed:\n%s", pushes())
	}
	branch := options.ToBranch("release/v1")
	again := planCommand(release.Planned(tree, branch))
	if !strings.Contains(again, ":refs/heads/release/v1 GAME_TAG_OBJECT_ID:refs/tags/v1") {
		t.Errorf("the plan for a branch is %q", again)
	}
	if _, err := release.Push(tree, options); err != nil {
		t.Fatal(err)
	}
	if log := pushes(); !sentAsPlanned(log, want) {
		t.Errorf("the push was not the plan's %q:\n%s", want, log)
	}
	if _, err := tree.Git("push", dist, ":refs/tags/v1"); err != nil {
		t.Fatal(err)
	}
	skipped := release.Planned(tree, options)
	if !skipped.Skipped() || strings.Contains(planCommand(skipped), "main") {
		t.Errorf("the plan for what main holds is %q",
			planCommand(skipped))
	}
	before := pushes()
	if _, err := release.Push(tree, options); err != nil {
		t.Fatal(err)
	}
	last := strings.TrimPrefix(pushes(), before)
	if !sentAsPlanned(last, planCommand(skipped)) {
		t.Errorf("the push was not the plan's %q:\n%s",
			planCommand(skipped), last)
	}
}

// planning writes nothing: no tag, no ref, nothing on dist.
func TestPlanningChangesNoRefs(t *testing.T) {
	tree, dist, options := preparedRelease(t)
	refs := tree.Dir()
	before, _ := tree.Git("for-each-ref")
	plan := release.Planned(tree, options)
	after, _ := tree.Git("for-each-ref")
	if before != after {
		t.Errorf("planning changed refs in %s:\n%s\n%s", refs, before, after)
	}
	nothingSent(t, tree, dist)
	if plan.Skipped() {
		t.Errorf("nothing is on dist, and the plan says it is skipped")
	}
}

// refusedAt is whether the plan has a line that refuses at the step.
func refusedAt(plan release.Plan, step string) bool {
	for _, line := range plan.Lines() {
		if line.Step() == step {
			return true
		}
	}
	return false
}

// a dist that already has the tag is refused by the push before it makes
// a tag or pushes, and by the plan at the same step: one check, two uses.
func TestPushAndPlanRefuseATagDistAlreadyHas(t *testing.T) {
	tree, dist, options := preparedRelease(t)
	if _, err := tree.Git("push", dist, "HEAD:refs/tags/v1"); err != nil {
		t.Fatal(err)
	}
	calls := recordingGit(t)
	_, err := release.Push(tree, options)
	if err == nil || !strings.Contains(err.Error(),
		"dist already has the tag v1") ||
		!strings.Contains(err.Error(), "push again") {
		t.Fatalf("the push said: %v", err)
	}
	if strings.Contains(calls(), "tag -a") ||
		strings.Contains(calls(), "push --atomic") {
		t.Errorf("a tag was made or a push tried:\n%s", calls())
	}
	if kept, _ := tree.Git("tag", "-l"); kept != "" {
		t.Errorf("a local tag was left: %q", kept)
	}
	if !refusedAt(release.Planned(tree, options), "dist's refs") {
		t.Errorf("the plan does not refuse at dist's refs")
	}
}

// the same for a release branch, when the push is to a branch.
func TestPushAndPlanRefuseABranchDistAlreadyHas(t *testing.T) {
	tree, dist, options := preparedRelease(t)
	branch := options.ToBranch("release/v1")
	onDist := "HEAD:refs/heads/release/v1"
	if _, err := tree.Git("push", dist, onDist); err != nil {
		t.Fatal(err)
	}
	_, err := release.Push(tree, branch)
	if err == nil || !strings.Contains(err.Error(),
		"dist already has the branch release/v1") {
		t.Fatalf("the push said: %v", err)
	}
	if !refusedAt(release.Planned(tree, branch), "dist's refs") {
		t.Errorf("the plan does not refuse at dist's refs")
	}
	if refusedAt(release.Planned(tree, options), "dist's refs") {
		t.Errorf("a branch is a refusal of a push to main")
	}
}
