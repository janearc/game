package main

import (
	"io"
	"strings"
	"testing"
)

func TestReleaseRefusesCommitChangedByChecks(t *testing.T) {
	for _, stack := range []bool{false, true} {
		name := "flat"
		if stack {
			name = "stack"
		}
		t.Run(name, func(t *testing.T) {
			one, _, road, dist := stickyFixture(t)
			commitFile(t, one, ".gitignore", "bin/\n", "ignore build output")
			script := scripted(t, "printf changed > a.txt\n"+
				"git add a.txt\ngit commit -qm during-check")
			cfg := cfgWith(t, "", road, dist, "target test :: "+script)
			var err error
			if stack {
				err = releaseStack(one, cfg, "v1", "dist", releaseCheckAsk{},
					io.Discard, testCommit, testBuilt)
			} else {
				err = releasePrepare(one, cfg, "v1", releaseCheckAsk{},
					io.Discard, testCommit, testBuilt)
			}
			if err == nil || !strings.Contains(err.Error(),
				"changed during release checks") {
				t.Fatalf("release did not refuse: %v", err)
			}
			if _, err := one.Git("rev-parse", "--verify",
				"refs/game/release/v1"); err == nil {
				t.Fatal("release ref was written")
			}
		})
	}
}
