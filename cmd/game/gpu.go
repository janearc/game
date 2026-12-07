package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/repo"
)

// testLanes is the lanes a test run of those packages in dir takes, in
// the order it takes them: the tests lane, and the gpu lane after it
// when the packages, or what they and their tests import, are among the
// packages the gpu lines name.
func testLanes(dir string, cfg config.Config, packages []string) []string {
	kinds := []string{testsLane}
	if reachesGPU(dir, cfg.GPU(), packages, os.Stderr) {
		kinds = append(kinds, gpuLane)
	}
	return kinds
}

// reachesGPU is whether the packages, with what they and their tests
// import, take in any package the gpu patterns name. go list says both.
// A run game cannot tell of takes the gpu lane, and says so on errs: a
// wrong guess costs a wait, where two runs on the GPU at once cost both.
func reachesGPU(dir string, gpu, packages []string, errs io.Writer) bool {
	if count.None(len(gpu)) {
		return false
	}
	// Go owns its test flags, their values and the test binary's argument
	// boundary. Plain package patterns are also valid go list operands.
	// Named source files produce command-line-arguments, which cannot be
	// matched to a configured GPU package by import path.
	for _, word := range packages {
		if strings.HasPrefix(word, "-") || strings.HasSuffix(word, ".go") {
			fmt.Fprintln(errs, "lanes: go test options or source files require the gpu lane")
			return true
		}
	}
	driving, err := listed(dir, gpu)
	var reached []string
	if err == nil {
		asked := append([]string{"-deps", "-test"}, packages...)
		reached, err = listed(dir, asked)
	}
	if err != nil {
		fmt.Fprintf(errs, "lanes: cannot tell whether these tests "+
			"reach the GPU, so they take the gpu lane: %v\n", err)
		return true
	}
	drivers := make(map[string]bool, len(driving))
	for _, pkg := range driving {
		drivers[pkg] = true
	}
	for _, pkg := range reached {
		if drivers[pkg] {
			return true
		}
	}
	return false
}

// listed is the import path of every package go list gives for the
// arguments, in dir.
func listed(dir string, args []string) ([]string, error) {
	asked := append([]string{"list", "-f", "{{.ImportPath}}"}, args...)
	cmd := exec.Command("go", asked...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list %s: %w",
			strings.Join(args, " "), err)
	}
	return strings.Fields(string(out)), nil
}

// suiteLanes is the lanes the whole suite of the tree here takes.
func suiteLanes(here repo.Repo, cfg config.Config) ([]*lane, error) {
	kinds := testLanes(here.Dir(), cfg, []string{"./..."})
	suite := lanes.Of(here.Dir())
	return takeLanes(lanesOf(cfg), kinds, suite)
}

// takeLanes takes a lane of each kind, in the order given, of the lanes
// known. A lane that cannot be taken lets the ones taken before it go,
// and is the error.
func takeLanes(known laneSet, kinds []string, run lanes.Run) ([]*lane,
	error) {
	var held []*lane
	for _, kind := range kinds {
		taken, err := waitForLane(known, kind, run)
		if err != nil {
			letGo(held, err)
			return nil, err
		}
		held = append(held, taken)
	}
	return held, nil
}
