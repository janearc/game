package release_test

import (
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
)

// A named Git remote still receives exactly the release the plan describes.
func TestPushAndPlanUseNamedRemoteAfterSeparator(t *testing.T) {
	tree, dist, _ := preparedRelease(t)
	if _, err := tree.Git("remote", "add", "release-target", dist); err != nil {
		t.Fatal(err)
	}
	options := release.For("x", "release-target", "v1").Swept(sworn, nil, nil)
	log := recordingGit(t)
	plan := planCommand(release.Planned(tree, options))
	if !strings.HasPrefix(plan, "push --atomic --force-with-lease=") ||
		!strings.Contains(plan, " -- release-target ") {
		t.Fatalf("unexpected push plan: %q", plan)
	}
	result, err := release.Push(tree, options)
	if err != nil {
		t.Fatal(err)
	}
	if !sentAsPlanned(log(), plan) {
		t.Fatalf("real push did not match plan %q: %s", plan, log())
	}
	refs, err := tree.RemoteRefs("release-target", "v1", "")
	if err != nil || refs.Main() != result.Commit() ||
		refs.Tag() != result.Commit() {
		t.Fatalf("main and tag not sent to local remote: %v", err)
	}
}
