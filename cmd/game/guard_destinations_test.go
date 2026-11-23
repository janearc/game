package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestGuardMatchesNamedRemoteAndAliases(t *testing.T) {
	one, _, road, dist := stickyFixture(t)
	gitAt(t, one.Dir(), "remote", "add", "distribution", dist)
	gitAt(t, one.Dir(), "remote", "add", "another-name", dist)
	if err := guard(one, "distribution", &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"distribution", "another-name", dist} {
		_, err := one.Git("push", "--", target, "HEAD:refs/heads/blocked")
		if err == nil || !strings.Contains(err.Error(), "refused:") ||
			!strings.Contains(err.Error(), dist) {
			t.Errorf("push to %q: %v", target, err)
		}
	}
	if _, err := one.Git("push", "--", road, "HEAD:refs/heads/allowed"); err != nil {
		t.Fatalf("road push was blocked: %v", err)
	}
	if _, err := one.GitEnv([]string{"GAME_RELEASE_PUSH=1"}, "push", "--",
		"distribution", "HEAD:refs/heads/allowed"); err != nil {
		t.Fatalf("marked release push was blocked: %v", err)
	}
}

func TestGuardMatchesRewrittenPushURL(t *testing.T) {
	for _, rule := range []string{"insteadOf", "pushInsteadOf"} {
		t.Run(rule, func(t *testing.T) {
			one, _, _, dist := stickyFixture(t)
			gitAt(t, one.Dir(), "config", "url."+dist+"."+rule, "shortcut:")
			if err := guard(one, "shortcut:", &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			_, err := one.Git("push", "--", dist, "HEAD:refs/heads/blocked")
			if err == nil || !strings.Contains(err.Error(), "refused:") {
				t.Fatalf("push to rewritten dist: %v", err)
			}
		})
	}
}

func TestGuardReresolvesNamedRemoteAtPushTime(t *testing.T) {
	one, _, road, dist := stickyFixture(t)
	gitAt(t, one.Dir(), "remote", "add", "distribution", dist)
	if err := guard(one, "distribution", &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	gitAt(t, one.Dir(), "remote", "set-url", "--push", "distribution", road)
	_, err := one.Git("push", "--", road, "HEAD:refs/heads/blocked")
	if err == nil || !strings.Contains(err.Error(), "refused:") {
		t.Fatalf("push to changed named destination: %v", err)
	}
}
