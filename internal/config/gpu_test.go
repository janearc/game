package config_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

// gpu lines are read in the order .game says them, each a package
// pattern inside the repository.
func TestGPULinesAreThePatternsInOrder(t *testing.T) {
	var cfg config.Config
	src := "gpu ./gpu/...\ngpu ./orbit\ngpu .\ngpu ./...\n"
	if err := cfg.Parse(strings.NewReader(src), ".game", "/h",
		false); err != nil {
		t.Fatal(err)
	}
	want := []string{"./gpu/...", "./orbit", ".", "./..."}
	if !slices.Equal(cfg.GPU(), want) {
		t.Errorf("gpu lines read as %q, want %q", cfg.GPU(), want)
	}
}

// a .game with no gpu line names no package.
func TestNoGPULineIsNoPackage(t *testing.T) {
	var cfg config.Config
	if err := cfg.Parse(strings.NewReader("name x\n"), ".game", "/h",
		false); err != nil || len(cfg.GPU()) != len([]string{}) {
		t.Errorf("no gpu line: %q, %v", cfg.GPU(), err)
	}
}

// a pattern that is not inside the repository, or not one of its
// folders, is refused at the line.
func TestGPURefusesWhatIsNotInsideTheRepository(t *testing.T) {
	for _, src := range []string{
		"gpu /abs/gpu\n", "gpu ../outside\n", "gpu ./../outside\n",
		"gpu gpu\n", "gpu example.com/x/gpu\n", "gpu ./a b\n",
	} {
		var cfg config.Config
		err := cfg.Parse(strings.NewReader(src), ".game", "/h", false)
		if err == nil {
			t.Errorf("%q: taken as %q, want it refused", src, cfg.GPU())
		}
	}
}

// gpu packages are a repository's; the dotfile cannot say them.
func TestGPUIsNotTheDotfiles(t *testing.T) {
	var cfg config.Config
	err := cfg.Parse(strings.NewReader("gpu ./gpu\n"), "config", "/h",
		true)
	if err == nil || !strings.Contains(err.Error(), ".game") {
		t.Errorf("the dotfile's gpu line: %v, want it refused", err)
	}
}
