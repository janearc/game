package main

import (
	"strings"
	"testing"
)

// nowhere is a remote road that no test reaches: a refusal
// has to come before git is asked to go there.
const nowhere = "nowhere.invalid:x/y.git"

// notTaken is what game says when a remote road refuses a branch.
const notTaken = "is not main or an rc"

// TestARemoteRoadTakesOnlyMainAndAnRC holds that a remote road takes
// main and an rc and refuses every other branch, and that a local road
// takes every branch, as it always has.
func TestARemoteRoadTakesOnlyMainAndAnRC(t *testing.T) {
	one, _, _, _ := stickyFixture(t)
	cases := []struct {
		road, branch string
		refused      bool
	}{
		{nowhere, "rc-v0.1.13", false},
		{nowhere, "rc-v10.20.300", false},
		{"https://nowhere.invalid/org/project-road.git",
			"rc-v0.1.14", false},
		{"ssh://nowhere.invalid/org/project-road.git",
			"topic/x", true},
		{nowhere, "main", false},
		{nowhere, "mainline", true},
		{nowhere, "topic/main", true},
		{nowhere, "topic/modules", true},
		{nowhere, "rc-v0.1", true},
		{nowhere, "rc-0.1.13", true},
		{nowhere, "rc-v0.1.13-fix", true},
		{nowhere, "xrc-v0.1.13", true},
		{nowhere, "rc-v0.1.13/topic", true},
		{"/srv/roots/project-road.git", "topic/modules", false},
		{"../roots/project-road.git", "main", false},
		{"file:///srv/roots/project-road.git", "topic/x", false},
	}
	for _, each := range cases {
		err := leavesRefused(one, each.road, each.branch)
		if (err != nil) != each.refused {
			t.Errorf("%s to %s: refused %v, want %v (%v)",
				each.branch, each.road, err != nil, each.refused,
				err)
		}
	}
}

// TestARewriteToARemoteIsSeen holds that a road written as a path that
// git rewrites to a url is refused a work branch: where git sends the
// push is what counts, not how the road is spelled.
func TestARewriteToARemoteIsSeen(t *testing.T) {
	one, _, _, _ := stickyFixture(t)
	gitAt(t, one.Dir(), "config",
		"url.nowhere.invalid:.pushInsteadOf", "/mirror/")
	if err := leavesRefused(one, "/mirror/x.git", "topic/x"); err == nil {
		t.Error("a path rewritten to a url took a work branch")
	}
	if err := leavesRefused(one, "/elsewhere/x.git", "topic/x"); err != nil {
		t.Errorf("a path with no rewrite was refused: %v", err)
	}
}

// TestPushRefusesAWorkBranchToARemoteRoad drives game push itself: a
// work branch to a remote road is refused with game's words, before git
// is asked to reach it.
func TestPushRefusesAWorkBranchToARemoteRoad(t *testing.T) {
	one, _, dists := manyFixture(t)
	gitAt(t, one.Dir(), "switch", "-q", "-c", "topic/x")
	cfg := manyConfig(t, []string{nowhere}, onlyFirst(dists))
	driven, _ := consoleFor(false, "")
	err := pushRoad(one, cfg, driven)
	if err == nil || !strings.Contains(err.Error(), notTaken) {
		t.Errorf("game push of a work branch elsewhere: %v", err)
	}
}

// TestStickRefusesBeforeItCommits holds that game stick on a branch a
// remote road does not take is refused before its claim is committed,
// so the branch is left as it was.
func TestStickRefusesBeforeItCommits(t *testing.T) {
	one, _, dists := manyFixture(t)
	gitAt(t, one.Dir(), "switch", "-q", "-c", "topic/x")
	before := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	cfg := manyConfig(t, []string{nowhere}, onlyFirst(dists))
	driven, _ := consoleFor(false, "")
	err := stick(one, cfg, driven)
	if err == nil || !strings.Contains(err.Error(), notTaken) {
		t.Errorf("game stick of a work branch elsewhere: %v", err)
	}
	if after := gitAt(t, one.Dir(), "rev-parse", "HEAD"); after != before {
		t.Errorf("stick committed before its refusal: %s to %s",
			before, after)
	}
}
