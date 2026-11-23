package release_test

import (
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
)

// a push with --pr sends the branch and the tag. The push that follows,
// to main, finds dist's tag already at this release's commit: that is
// this release, so the main alone is sent and the tag is left as it is.
// Once main holds it too, nothing is sent at all.
func TestPushAfterThePullRequestSendsOnlyTheMain(t *testing.T) {
	tree, dist, options := preparedRelease(t)
	sent, err := release.Push(tree, options.ToBranch("release/v1"))
	if err != nil {
		t.Fatalf("the pull request's push: %v", err)
	}
	commit := sent.Commit()
	tagged, _ := tree.Git("ls-remote", dist, "refs/tags/v1")
	calls := recordingGit(t)
	plan := release.Planned(tree, options)
	if refusedAt(plan, "dist's refs") {
		t.Errorf("the plan refuses the release's own tag")
	}
	main := "push --atomic --force-with-lease=refs/heads/main: -- " +
		dist + " " + commit + ":refs/heads/main"
	if got := planCommand(plan); got != main {
		t.Errorf("the plan is %q, want %q", got, main)
	}
	if _, err := release.Push(tree, options); err != nil {
		t.Fatalf("the push to main: %v", err)
	}
	if at, _ := tree.RemoteMain(dist); at != commit {
		t.Errorf("dist's main is %q, want %s", at, commit)
	}
	if now, _ := tree.Git("ls-remote", dist, "refs/tags/v1"); now != tagged {
		t.Errorf("dist's tag was %q, is now %q", tagged, now)
	}
	for _, call := range strings.Split(calls(), "\n") {
		if strings.HasPrefix(call, "tag ") || (strings.HasPrefix(call,
			"push ") && strings.Contains(call, "refs/tags/v1")) {
			t.Errorf("the tag was made or sent again: %s", call)
		}
	}
	before := calls()
	if _, err := release.Push(tree, options); err != nil {
		t.Fatalf("the push of what dist holds: %v", err)
	}
	if again := strings.TrimPrefix(calls(), before); strings.Contains(
		"\n"+again, "\npush ") {
		t.Errorf("a push was made for what dist holds:\n%s", again)
	}
}

// Anti-test: an annotated tag on dist at another commit is not this
// release, so reading through the tag to its commit still refuses it.
func TestPushRefusesAnAnnotatedTagAtAnotherCommit(t *testing.T) {
	tree, dist, options := preparedRelease(t)
	if _, err := tree.Git("tag", "-a", "-m", "elsewhere", "v1",
		"HEAD"); err != nil {
		t.Fatal(err)
	}
	if _, err := tree.Git("push", dist, "refs/tags/v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := tree.Git("tag", "-d", "v1"); err != nil {
		t.Fatal(err)
	}
	_, err := release.Push(tree, options)
	if err == nil || !strings.Contains(err.Error(),
		"dist already has the tag v1") {
		t.Fatalf("the push said: %v", err)
	}
	if !refusedAt(release.Planned(tree, options), "dist's refs") {
		t.Errorf("the plan does not refuse at dist's refs")
	}
	if main, _ := tree.RemoteMain(dist); main != "" {
		t.Errorf("dist's main moved to %s", main)
	}
}
