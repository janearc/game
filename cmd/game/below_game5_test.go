package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestReleaseAndDiffInspectNestedGame5(t *testing.T) {
	one, _, road, dist := stickyFixture(t)
	commitFiles(t, one.Dir(), map[string]string{
		"sub/.game5/omissions/paths.game": "reports\n",
		"sub/reports/note.md":             "a note\n",
	})
	cfg := cfgFor(t, "ada", road, dist)
	var output bytes.Buffer
	err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, &output,
		testCommit, testBuilt)
	if !refused(err, "refused: 1 said below the top") ||
		!strings.Contains(output.String(),
			"sub/.game5/omissions/paths.game: omit reports") {
		t.Fatalf("prepare: %v; %s", err, output.String())
	}
	if kept, _ := one.Git("rev-parse", "--verify",
		"-q", refOf("v1")); kept != "" {
		t.Fatalf("refused prepare left a release ref: %s", kept)
	}
	output.Reset()
	if err := releaseDiff(one, cfg, "v1", words(t), &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "would be refused: "+
		"sub/.game5/omissions/paths.game: omit reports") {
		t.Fatalf("diff missed nested setting: %s", output.String())
	}
	covered := cfgWith(t, "ada", road, dist, "omit sub/reports")
	if err := releasePrepare(one, covered, "v1", releaseCheckAsk{}, io.Discard,
		testCommit, testBuilt); err != nil {
		t.Fatalf("top-level omit should cover nested setting: %v", err)
	}
}
