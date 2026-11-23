package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

// staged is a config with a pre-build target and a target to build,
// each one script's step.
func staged(t *testing.T, before, build string) config.Config {
	t.Helper()
	return gamed(t,
		"target "+preBuild+" :: "+scripted(t, before),
		"target made :: "+scripted(t, build))
}

// a pre-build that fails stops the build before anything is built, and
// says it was the pre-build.
func TestAFailingPreBuildStopsTheBuild(t *testing.T) {
	t.Parallel()
	r := cleaned(t, "root", nil)
	cfg := staged(t, "exit 1", "touch built")
	err := buildWord(r, cfg, []string{"made"}, stackAsk{}, &bytes.Buffer{},
		false, os.Executable)
	if err == nil || !strings.HasPrefix(err.Error(), "build pre-build:") {
		t.Errorf("a failing pre-build: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir(), "built")); err == nil {
		t.Error("the build ran after its pre-build failed")
	}
}

// a pre-build that passes runs before the build it comes before.
func TestAPassingPreBuildRunsFirst(t *testing.T) {
	t.Parallel()
	r := cleaned(t, "root", nil)
	cfg := staged(t, "touch checked", "test -f checked")
	if err := buildWord(r, cfg, []string{"made"}, stackAsk{},
		&bytes.Buffer{}, false, os.Executable); err != nil {
		t.Errorf("the build did not find the pre-build's work: %v", err)
	}
}

// the anti-test: with no pre-build described, a build is only the build.
func TestABuildWithNoPreBuildIsOnlyTheBuild(t *testing.T) {
	t.Parallel()
	r := cleaned(t, "root", nil)
	cfg := gamed(t, "target made :: "+scripted(t, "touch built"))
	if err := buildWord(r, cfg, []string{"made"}, stackAsk{},
		&bytes.Buffer{}, false, os.Executable); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir(), "built")); err != nil {
		t.Errorf("the build did not run: %v", err)
	}
}

// building the pre-build by its name runs it once, not twice.
func TestBuildingThePreBuildRunsItOnce(t *testing.T) {
	t.Parallel()
	r := cleaned(t, "root", nil)
	cfg := staged(t, "echo ran >> runs", "true")
	if err := buildWord(r, cfg, []string{preBuild}, stackAsk{},
		&bytes.Buffer{}, false, os.Executable); err != nil {
		t.Fatal(err)
	}
	runs, err := os.ReadFile(filepath.Join(r.Dir(), "runs"))
	if err != nil || string(runs) != "ran\n" {
		t.Errorf("ran %q, %v", runs, err)
	}
}

// check stops at a failing pre-build too, before gofmt, vet or a test:
// the runner is never asked.
func TestCheckStopsAtAFailingPreBuild(t *testing.T) {
	t.Parallel()
	r := cleaned(t, "root", map[string]string{"go.mod": "module x\n"})
	stand := &asked{}
	err := check(r, staged(t, "exit 1", "true"), stand.run, &bytes.Buffer{})
	if err == nil || !strings.HasPrefix(err.Error(), "build pre-build:") {
		t.Errorf("check after a failing pre-build: %v", err)
	}
	if stand.said != nil {
		t.Errorf("check went on to run %q", stand.said)
	}
}
