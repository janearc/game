package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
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
	return slices.ContainsFunc(reached, among{driving}.has)
}

// among is a list of packages to be found in.
type among struct{ packages []string }

// has is whether the package is one of them.
func (in among) has(pkg string) bool {
	return slices.Contains(in.packages, pkg)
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

// testPackages is the package patterns among go test's arguments: the
// words that begin with a dot, or with the module's own path. With none,
// go test tests the package in its folder, and so is it here.
//
// The word after a flag that takes its value as the next word is that
// value, not a package: `-run .` and `-bench .` name no package.
func testPackages(args []string, module string) []string {
	var found []string
	value := false
	for _, word := range args {
		if value {
			value = false
			continue
		}
		// a flag begins with a dash, so it is never a pattern below
		value = takesNext(word)
		ours := module != "" && strings.HasPrefix(word, module)
		if strings.HasPrefix(word, ".") || ours {
			found = append(found, word)
		}
	}
	if count.None(len(found)) {
		return []string{"."}
	}
	return found
}

// takesNext is whether the word is a go test flag whose value is the
// word after it: one of goTestValued, with one dash or two, test. or not.
// A flag that gives its value after an equals sign is named no such
// thing, and takes no next word.
func takesNext(word string) bool {
	if !strings.HasPrefix(word, "-") {
		return false
	}
	name := strings.TrimPrefix(strings.TrimLeft(word, "-"), "test.")
	return slices.Contains(goTestValued, name)
}

// goTestValued is the go test flags that take a value, defined by go help
// testflag and go help build.
var goTestValued = []string{
	"bench", "benchtime", "blockprofile", "blockprofilerate", "count",
	"coverpkg", "coverprofile", "covermode", "cpu", "cpuprofile", "fuzz",
	"fuzzcachedir", "fuzzminimizetime", "fuzztime", "list", "memprofile",
	"memprofilerate", "mutexprofile", "mutexprofilefraction", "o",
	"outputdir", "parallel", "run", "skip", "shuffle", "timeout", "trace",
	"vet", "exec", "p", "tags", "ldflags", "gcflags", "asmflags", "mod",
	"modfile", "overlay", "pgo", "toolexec", "C",
}

// suiteLanes is the lanes the whole suite of the tree here takes.
func suiteLanes(here repo.Repo, cfg config.Config) ([]*lane, error) {
	kinds := testLanes(here.Dir(), cfg, []string{"./..."})
	suite := lanes.Of(here.Dir())
	return takeLanes(kinds, suite)
}

// takeLanes takes a lane of each kind, in the order given. A lane that
// cannot be taken lets the ones taken before it go, and is the error.
func takeLanes(kinds []string, run lanes.Run) ([]*lane, error) {
	var held []*lane
	for _, kind := range kinds {
		taken, err := waitForLane(kind, run)
		if err != nil {
			letGo(held, err)
			return nil, err
		}
		held = append(held, taken)
	}
	return held, nil
}
