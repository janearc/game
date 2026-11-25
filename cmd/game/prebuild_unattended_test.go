package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// unattended, a pre-build that would fail is not run: the build goes on,
// and the output says the pre-build was skipped and why.
func TestAnUnattendedBuildSkipsThePreBuildAndSaysSo(t *testing.T) {
	t.Setenv(unattendedEnv, "1")
	r := cleaned(t, "root", nil)
	cfg := staged(t, "exit 1", "touch built")
	var out bytes.Buffer
	if err := buildWord(r, cfg, []string{"made"}, stackAsk{}, &out,
		false, os.Executable); err != nil {
		t.Fatalf("an unattended build stopped: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir(), "built")); err != nil {
		t.Errorf("the build did not run: %v", err)
	}
	if !strings.Contains(out.String(), "pre-build skipped: "+unattendedEnv) {
		t.Errorf("the skip was not said: %q", out.String())
	}
}

// the anti-test: with the variable empty, the same failing pre-build still
// stops the build.
func TestAnAttendedBuildStillStopsAtAFailingPreBuild(t *testing.T) {
	t.Setenv(unattendedEnv, "")
	r := cleaned(t, "root", nil)
	cfg := staged(t, "exit 1", "touch built")
	err := buildWord(r, cfg, []string{"made"}, stackAsk{}, &bytes.Buffer{},
		false, os.Executable)
	if err == nil || !strings.HasPrefix(err.Error(), "build pre-build:") {
		t.Errorf("an attended build with a failing pre-build: %v", err)
	}
}
