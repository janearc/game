package main

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gpuModule is a module of three packages: gpu, which the .game says
// drives the GPU; uses, which imports it; and apart, which does not, but
// whose test does. Each has a test that passes.
func gpuModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/g\n\ngo 1.26\n")
	write(t, filepath.Join(dir, ".game"), "name g\ngpu ./gpu/...\n")
	write(t, filepath.Join(dir, "gpu", "gpu.go"),
		"package gpu\n\n// Draw draws.\nfunc Draw() int { return 1 }\n")
	write(t, filepath.Join(dir, "uses", "uses.go"), "package uses\n\n"+
		"import \"example.com/g/gpu\"\n\n// Drawn draws.\n"+
		"func Drawn() int { return gpu.Draw() }\n")
	write(t, filepath.Join(dir, "apart", "apart.go"),
		"package apart\n\n// Alone is alone.\nfunc Alone() int { return 1 }\n")
	write(t, filepath.Join(dir, "apart", "apart_test.go"), "package apart\n\n"+
		"import (\n\t\"testing\"\n\n\t\"example.com/g/gpu\"\n)\n\n"+
		"func TestAlone(t *testing.T) {\n\tif Alone() != gpu.Draw() {\n"+
		"\t\tt.Fatal(\"apart\")\n\t}\n}\n")
	write(t, filepath.Join(dir, "plain", "plain.go"),
		"package plain\n\n// Plain is plain.\nfunc Plain() int { return 1 }\n")
	return dir
}

// a package that imports a gpu package reaches the GPU, and so does one
// whose test does; one that touches none does not.
func TestReachesGPUThroughImportsAndTests(t *testing.T) {
	t.Parallel()
	dir := gpuModule(t)
	gpu := []string{"./gpu/..."}
	var errs bytes.Buffer
	for _, pkg := range []string{"./gpu", "./uses", "./apart", "./..."} {
		if !reachesGPU(dir, gpu, []string{pkg}, &errs) {
			t.Errorf("%s did not reach the GPU (%q)", pkg, errs.String())
		}
	}
	if reachesGPU(dir, gpu, []string{"./plain"}, &errs) {
		t.Errorf("./plain reached the GPU (%q)", errs.String())
	}
}

// with no gpu line nothing reaches the GPU, and go list is not asked.
func TestNoGPULineReachesNothing(t *testing.T) {
	t.Parallel()
	var errs bytes.Buffer
	if reachesGPU(t.TempDir(), nil, []string{"./..."}, &errs) ||
		errs.Len() != len("") {
		t.Errorf("no gpu line reached the GPU: %q", errs.String())
	}
}

// a run go list cannot answer for takes the gpu lane, and says why.
func TestARunGoListCannotAnswerForTakesTheGPU(t *testing.T) {
	t.Parallel()
	var errs bytes.Buffer
	if !reachesGPU(gpuModule(t), []string{"./gpu"},
		[]string{"./no-such-package"}, &errs) ||
		!strings.Contains(errs.String(), "cannot tell whether") {
		t.Errorf("an unanswered run: %q", errs.String())
	}
}

// go test's package patterns are the words that begin with a dot or the
// module's path; with none, the folder's own package.
func TestTestPackagesAreThePatternsAmongTheArguments(t *testing.T) {
	t.Parallel()
	got := testPackages([]string{"-run", "TestX", "./psf", "-count=1",
		"example.com/g/uses", "-v", "../other"}, "example.com/g")
	want := []string{"./psf", "example.com/g/uses", "../other"}
	if !slices.Equal(got, want) {
		t.Errorf("packages %q, want %q", got, want)
	}
	none := testPackages([]string{"-run", "TestX"}, "")
	if !slices.Equal(none, []string{"."}) {
		t.Errorf("no package named: %q", none)
	}
}

// a flag's value that begins with a dot is the flag's, not a package:
// -bench ., -run ., -o ./bin, in one dash or two, test. or not. a flag
// that says its value after an equals sign takes no next word.
func TestAFlagsValueIsNoPackage(t *testing.T) {
	t.Parallel()
	got := testPackages([]string{"-bench", ".", "--run", ".",
		"-test.o", "./bin/x.test", "-count=1", "./kept", "-v",
		"./also"}, "")
	want := []string{"./kept", "./also"}
	if !slices.Equal(got, want) {
		t.Errorf("packages %q, want %q", got, want)
	}
}

// a check, or a game test, whose tests reach the GPU waits for the gpu
// lane after the tests lane; one whose tests do not takes none.
func TestATestRunThatReachesTheGPUWaitsForItsLane(t *testing.T) {
	freshHome(t)
	dir := gpuModule(t)
	if !waitedForGPU(t, dir, "check") {
		t.Error("check of a module that drives the GPU did not wait")
	}
	if !waitedForGPU(t, dir, "test", "--", "-count=1", "./uses") {
		t.Error("game test of ./uses did not wait for the gpu lane")
	}
	if waitedForGPU(t, dir, "test", "--", "-count=1", "./plain") {
		t.Error("game test of ./plain waited for the gpu lane")
	}
}
