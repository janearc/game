package main

import (
	"io"
	"strings"
	"testing"
)

func TestPrSlugUsesResolvedPushDestination(t *testing.T) {
	one, _, _, bare := stickyFixture(t)
	original := "https://github.com/old/repo"
	resolved := "https://github.com/new/repo"
	gitAt(t, one.Dir(), "config", "url."+resolved+".insteadOf", original)
	got, err := prSlug(one, pushWays{pr: true}, original)
	if err != nil || got != "new/repo" {
		t.Fatalf("resolved PR repository = %q, %v", got, err)
	}
	gitAt(t, one.Dir(), "config", "url."+resolved+".insteadOf", bare)
	gitAt(t, one.Dir(), "config", "url."+bare+".insteadOf", original)
	_, err = prSlug(one, pushWays{pr: true}, original)
	if err == nil || !strings.Contains(err.Error(), "not a GitHub repository") {
		t.Fatalf("local target accepted as GitHub: %v", err)
	}
}

func TestPrSlugUsesResolvedPushDestinationBeforePush(t *testing.T) {
	one, _, _, bare := stickyFixture(t)
	gitAt(t, one.Dir(), "config", "url."+bare+".insteadOf", githubDist)
	preparedAt(t, one, githubDist)
	cfg := cfgFor(t, "ada", "", githubDist)
	err := releasePushVia(one, cfg, "v1", pushWays{publish: true, pr: true},
		hubFor(t), io.Discard, testCommit, testBuilt)
	if err == nil || !strings.Contains(err.Error(), "not a GitHub repository") {
		t.Fatalf("resolved local destination accepted for PR: %v", err)
	}
	if refs := refsOn(t, bare); refs != "" {
		t.Fatalf("refused PR sent refs: %s", refs)
	}
}
