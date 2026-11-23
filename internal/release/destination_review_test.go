package release_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
)

func TestReleasePushRefusesDifferentReadAndPushTargets(t *testing.T) {
	tree, dist, _ := preparedRelease(t)
	other := filepath.Join(t.TempDir(), "other.git")
	out, err := exec.Command("git", "init", "--bare", other).CombinedOutput()
	if err != nil {
		t.Fatalf("init: %s: %v", out, err)
	}
	gitIn(t, tree.Dir(), "remote", "add", "dist", dist)
	gitIn(t, tree.Dir(), "remote", "set-url", "--push", "dist", other)
	for _, options := range []release.Options{
		release.For("x", "dist", "v1"),
		release.For("x", "dist", "v1").ToBranch("release/v1"),
		release.For("x", "dist", "v1").Signed(),
	} {
		if _, err := release.Push(tree, options); err == nil ||
			!strings.Contains(err.Error(), "reads") {
			t.Fatalf("different destinations: %v", err)
		}
		if plan := release.Planned(tree, options); plan.Read() {
			t.Fatal("plan read from a destination different from the push")
		}
	}
	nothingSent(t, tree, dist)
	nothingSent(t, tree, other)
}

func TestReleasePushRefusesMultiplePushTargets(t *testing.T) {
	tree, dist, _ := preparedRelease(t)
	other := filepath.Join(t.TempDir(), "other.git")
	out, err := exec.Command("git", "init", "--bare", other).CombinedOutput()
	if err != nil {
		t.Fatalf("init: %s: %v", out, err)
	}
	gitIn(t, tree.Dir(), "remote", "add", "dist", dist)
	gitIn(t, tree.Dir(), "remote", "set-url", "--add", "--push", "dist", dist)
	gitIn(t, tree.Dir(), "remote", "set-url", "--add", "--push", "dist", other)
	opts := release.For("x", "dist", "v1")
	if _, err := release.Push(tree, opts); err == nil ||
		!strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("multiple push destinations: %v", err)
	}
	nothingSent(t, tree, dist)
	nothingSent(t, tree, other)
}

func TestReleasePushDoesNotRewriteResolvedDestinationTwice(t *testing.T) {
	tree, dist, _ := preparedRelease(t)
	other := filepath.Join(t.TempDir(), "other.git")
	out, err := exec.Command("git", "init", "--bare", other).CombinedOutput()
	if err != nil {
		t.Fatalf("init: %s: %v", out, err)
	}
	// Both fetch and push of this alias resolve to dist. Pushing the resolved
	// dist as a new argument would instead rewrite it a second time to other.
	gitIn(t, tree.Dir(), "config", "url."+dist+".insteadOf", "game-destination:")
	gitIn(t, tree.Dir(), "config", "url."+other+".pushInsteadOf", dist)
	opts := release.For("x", "game-destination:", "v1")
	result, err := release.Push(tree, opts)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := tree.RemoteRefs("game-destination:", "v1", "")
	if err != nil || refs.Main() != result.Commit() ||
		refs.Tag() != result.Commit() {
		t.Fatalf("expected release at original destination: %v", err)
	}
	nothingSent(t, tree, other)
}

func TestReleasePushRefusesDifferentReadAndPushTargetsWithNewlines(
	t *testing.T,
) {
	tree, _, _ := preparedRelease(t)
	if _, err := tree.ReleaseDestination("local-with-newline\n"); err == nil {
		t.Fatal("newline in a destination was accepted")
	}
}
