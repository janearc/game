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
	if waitedForGPU(t, dir, "test", "--", "./plain") {
		t.Error("game test of ./plain waited for the gpu lane")
	}
}

func TestLaneDiscoveryMatchesGoSelection(t *testing.T) {
	dir := gpuModule(t)
	write(t, filepath.Join(dir, "root.go"), "package g\n")
	write(t, filepath.Join(dir, "plain", "tagged.go"), "//go:build draw\n\npackage plain\nimport _ \"example.com/g/gpu\"\n")
	for _, tc := range []struct {
		args []string
		gpu  bool
	}{
		{[]string{"all"}, true},
		{[]string{"-tags", "draw", "./plain"}, true},
		{[]string{"./plain", "-v", "literal", "-tags=draw"}, true},
		{[]string{"./plain", "-args", "./uses"}, true},
		{[]string{"./plain"}, false},
		{[]string{"./plain/plain.go"}, true},
		{nil, false},
		{[]string{"./plain", "-unknown-option"}, true},
		{[]string{"-test.fuzzcachedir", "/tmp", "./plain"}, true},
		{[]string{"-C", "/tmp", "./plain"}, true},
		{[]string{"-tags"}, true},
		{[]string{"---count=1", "./plain"}, true},
	} {
		var errs bytes.Buffer
		if got := reachesGPU(dir, []string{"./gpu"}, tc.args, &errs); got != tc.gpu {
			t.Errorf("%q: GPU=%t, want %t (%s)", tc.args, got, tc.gpu, &errs)
		}
	}
}

// bareLanes is the lanes a bare game test takes in gpuModule's tree with
// a package at its root of the body given, and what reachesGPU said on
// its errs, asked the same.
func bareLanes(t *testing.T, body string) ([]string, string) {
	t.Helper()
	dir := gpuModule(t)
	write(t, filepath.Join(dir, "root.go"), body)
	cfg := gamed(t, "gpu ./gpu/...")
	var errs bytes.Buffer
	reachesGPU(dir, cfg.GPU(), nil, &errs)
	return testLanes(dir, cfg, nil), errs.String()
}

// a bare game test runs the package in the folder it starts in, as go
// test does, so one whose package imports a gpu package takes the gpu
// lane, and says nothing of not knowing.
func TestABareTestOfAPackageThatReachesTheGPUTakesItsLane(t *testing.T) {
	t.Parallel()
	kinds, said := bareLanes(t, "package g\n\nimport _ \"example.com/g/gpu\"\n")
	if !slices.Equal(kinds, []string{testsLane, gpuLane}) || said != "" {
		t.Errorf("a bare test of a gpu package took %v (%q)", kinds, said)
	}
}

// the anti-test: a bare game test of a package that reaches no gpu
// package takes the tests lane alone.
func TestAntiABareTestOfAPlainPackageTakesNoGPULane(t *testing.T) {
	t.Parallel()
	kinds, said := bareLanes(t, "package g\n")
	if !slices.Equal(kinds, []string{testsLane}) || said != "" {
		t.Errorf("a bare test of a plain package took %v (%q)", kinds, said)
	}
}
