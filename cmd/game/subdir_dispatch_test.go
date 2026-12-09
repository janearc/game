package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// no verb's help speaks of this module: the verbs that find commands,
// keys and tests walk every module of the repository.
func TestNoHelpSpeaksOfThisModule(t *testing.T) {
	t.Parallel()
	for _, verb := range pzmVerbs() {
		if strings.Contains(verb.help, "this module") {
			t.Errorf("%s: %q", verb.name, verb.help)
		}
	}
}

// subdirTree is gpuModule's tree as a git repository with one commit,
// and the folder below its root that a person stands in.
func subdirTree(t *testing.T) (string, string) {
	t.Helper()
	dir := gpuModule(t)
	for _, words := range [][]string{{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.name=test", "-c", "user.email=test@example.com",
			"-c", "commit.gpgsign=false", "commit", "-q", "-m", "tree"}} {
		gitAt(t, dir, words...)
	}
	return dir, filepath.Join(dir, "uses")
}

// game check --stale, run as a person runs it from a folder below the
// root, checks the whole tree from the root: a second run finds every
// package with tests current and runs none.
func TestCheckStaleFromBelowTheRootChecksTheWholeTree(t *testing.T) {
	home := freshHome(t)
	_, below := subdirTree(t)
	var first, second, errs bytes.Buffer
	ran := gameIn(t, below, home, &first, &errs, "check", "--stale")
	if code := endedWith(t, ran.Run()); code != exitOK {
		t.Fatalf("first check: %d\n%s\n%s", code, &first, &errs)
	}
	again := gameIn(t, below, home, &second, &errs, "check", "--stale")
	if code := endedWith(t, again.Run()); code != exitOK ||
		!strings.Contains(second.String(), "current, not run") {
		t.Errorf("second check: %d\n%s\n%s", code, &second, &errs)
	}
}

// a bare game test from a folder below the root lists the gpu patterns,
// which are the root's, from that folder, cannot, and so takes the gpu
// lane: the safe way, as on rc-v0.5.7. this is today's behaviour, filed
// and not fixed here.
func TestABareTestFromBelowTheRootTakesTheGPULane(t *testing.T) {
	freshHome(t)
	_, below := subdirTree(t)
	if !waitedForGPU(t, below, "test") {
		t.Error("a bare game test from below the root took no gpu lane")
	}
}
