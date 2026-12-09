package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/modules"
)

// versionedTree is a git tree at root with a module at its top and one in
// azazel, with the go lines given.
func versionedTree(t *testing.T, rootGo, nestedGo string) string {
	t.Helper()
	here := cleaned(t, "root", map[string]string{
		"go.mod":        "module example.com/s\n\ngo " + rootGo + "\n",
		"azazel/go.mod": "module example.com/s/azazel\n\ngo " + nestedGo + "\n",
		"azazel/a.go":   "package azazel\n",
	})
	return here.Dir()
}

// vetted is the calls a check of the tree at dir asks of go vet.
func vetted(t *testing.T, dir string, stand *asked) ([]string, error) {
	t.Helper()
	err := checkInLane(repoAt(dir), blankConfig(), stand.run,
		&bytes.Buffer{}, coverAsk{})
	var out []string
	for _, line := range stand.said {
		if strings.Contains(line, " go vet ") {
			out = append(out, line)
		}
	}
	return out, err
}

// check vets the module at the root and the one nested in azazel, each
// from its own directory.
func TestCheckVetsEachModuleFromItsOwnDirectory(t *testing.T) {
	t.Parallel()
	got, err := vetted(t, versionedTree(t, "1.26", "1.26"), &asked{})
	want := []string{"root: go vet ./...", "azazel: go vet ./..."}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("vet asked %q, %v, want %q", got, err, want)
	}
}

// anti-test: a repository of one module is vetted once, as it was.
func TestAntiCheckVetsASingleModuleOnce(t *testing.T) {
	t.Parallel()
	here := cleaned(t, "root", map[string]string{"go.mod": "module x\n"})
	got, err := vetted(t, here.Dir(), &asked{})
	if err != nil || !reflect.DeepEqual(got, []string{"root: go vet ./..."}) {
		t.Errorf("vet asked %q, %v", got, err)
	}
}

// a vet that fails in the nested module fails the check, though the
// root's passed.
func TestCheckFailsWhenTheNestedModuleDoesNotVet(t *testing.T) {
	t.Parallel()
	stand := &asked{fail: "azazel: go vet"}
	_, err := vetted(t, versionedTree(t, "1.26", "1.26"), stand)
	if err == nil || !strings.Contains(err.Error(), "azazel: go vet") {
		t.Errorf("a nested vet that failed was passed: %v", err)
	}
}

// gofmt is the one of the toolchain of the newest go line among the
// modules, asked from that module's directory, and run once at the root.
func TestGofmtIsOfTheNewestGoLineAmongTheModules(t *testing.T) {
	t.Parallel()
	stand := &asked{}
	_, err := vetted(t, versionedTree(t, "1.26", "1.27"), stand)
	if err != nil || !slices.Contains(stand.said, "azazel: go env GOROOT") ||
		slices.Contains(stand.said, "root: go env GOROOT") ||
		!slices.ContainsFunc(stand.said, func(said string) bool {
			return strings.HasPrefix(said, "root: gofmt -l -w ")
		}) {
		t.Errorf("a newer nested go line: %v, asked %q", err, stand.said)
	}
}

// anti-test: a root as new as, or newer than, the nested module keeps the
// root's gofmt, as it was.
func TestAntiGofmtStaysWithTheRootWhenItIsNewest(t *testing.T) {
	t.Parallel()
	for _, goes := range [][2]string{{"1.27", "1.26"}, {"1.27", "1.27"}} {
		stand := &asked{}
		_, err := vetted(t, versionedTree(t, goes[0], goes[1]), stand)
		if err != nil || !slices.Contains(stand.said, "root: go env GOROOT") ||
			slices.Contains(stand.said, "azazel: go env GOROOT") {
			t.Errorf("go lines %v: %v, asked %q", goes, err, stand.said)
		}
	}
}

// clean runs go clean in each module, from the module's directory.
func TestCleanCleansEachModule(t *testing.T) {
	t.Parallel()
	here := repoAt(versionedTree(t, "1.26", "1.26"))
	stand := &asked{}
	if err := clean(here, blankConfig(), false, stand.run,
		&bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	want := []string{"root: go clean ./...", "azazel: go clean ./..."}
	if !reflect.DeepEqual(stand.said, want) {
		t.Errorf("clean asked %q, want %q", stand.said, want)
	}
}

// anti-test: one module is cleaned once.
func TestAntiCleanCleansASingleModuleOnce(t *testing.T) {
	t.Parallel()
	here := cleaned(t, "root", map[string]string{"go.mod": "module x\n"})
	stand := &asked{}
	if err := clean(here, blankConfig(), false, stand.run,
		&bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stand.said, []string{"root: go clean ./..."}) {
		t.Errorf("clean asked %q", stand.said)
	}
}

// toolsAt is a runner that keeps the directory and tool of each call, and
// has gosec find a file in the directory it was asked in.
type toolsAt struct {
	calls []string
}

// run is the runner.
func (stand *toolsAt) run(dir, name string, _ ...string) (string, error) {
	stand.calls = append(stand.calls,
		filepath.Base(dir)+" "+filepath.Base(name))
	if filepath.Base(name) != "gosec" {
		return "", nil
	}
	return `{"Issues":[{"severity":"HIGH","confidence":"HIGH",` +
		`"rule_id":"G104","details":"Errors unhandled.","file":"` +
		filepath.Join(dir, "x.go") + `","line":"3"}]}`, nil
}

// harden runs gosec and govulncheck in each module, and says the files
// the findings are in from the root.
func TestHardenGoRunsItsToolsInEachModule(t *testing.T) {
	dir := versionedTree(t, "1.26", "1.26")
	standTools(t, "gosec", "govulncheck")
	stand := &toolsAt{}
	found, err := hardenGo(dir, stand.run)
	want := []string{"root gosec", "root govulncheck", "azazel gosec",
		"azazel govulncheck"}
	if err != nil || !reflect.DeepEqual(stand.calls, want) {
		t.Fatalf("asked %q, %v, want %q", stand.calls, err, want)
	}
	var files []string
	for _, one := range found {
		files = append(files, one.File())
	}
	if !reflect.DeepEqual(files, []string{"x.go", "azazel/x.go"}) {
		t.Errorf("findings in %q", files)
	}
}

// anti-test: one module has its tools run once, and its files are as
// they were said.
func TestAntiHardenGoRunsItsToolsOnceInOneModule(t *testing.T) {
	here := cleaned(t, "root", map[string]string{"go.mod": "module x\n"})
	standTools(t, "gosec", "govulncheck")
	stand := &toolsAt{}
	found, err := hardenGo(here.Dir(), stand.run)
	if err != nil || len(stand.calls) != 2 || len(found) != 1 ||
		found[0].File() != "x.go" {
		t.Errorf("asked %q, %v, found %v", stand.calls, err, found)
	}
}

// goTwo is a tree of a module at its root, with a plain package, and a
// nested azazel module, with a gpu package and one that uses it.
func goTwo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/g\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "plain", "plain.go"),
		"package plain\n\n// Plain is plain.\nfunc Plain() int { return 1 }\n")
	write(t, filepath.Join(dir, "azazel", "go.mod"),
		"module example.com/g/azazel\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "azazel", "gpu", "gpu.go"),
		"package gpu\n\n// Draw draws.\nfunc Draw() int { return 1 }\n")
	write(t, filepath.Join(dir, "azazel", "uses", "uses.go"), "package uses\n\n"+
		"import \"example.com/g/azazel/gpu\"\n\n// Drawn draws.\n"+
		"func Drawn() int { return gpu.Draw() }\n")
	return dir
}

// the tests of a tree reach the GPU when only the nested module does.
func TestReachesGPUWhenOnlyTheNestedModuleDoes(t *testing.T) {
	dir := goTwo(t)
	var errs bytes.Buffer
	if !reachesGPU(dir, []string{"./azazel/gpu/..."}, []string{"./..."},
		&errs) || errs.Len() != 0 {
		t.Errorf("the nested module reaches the GPU: %q", errs.String())
	}
}

// anti-test: a gpu line for a package of the root is not asked of the
// nested module, where go list would refuse it and the answer would be
// the gpu lane for want of one: the answer is the root's, with nothing
// said.
func TestAntiAGPULineOfTheRootIsNotAskedOfTheNestedModule(t *testing.T) {
	dir := goTwo(t)
	write(t, filepath.Join(dir, "gpu", "gpu.go"),
		"package gpu\n\n// Draw draws.\nfunc Draw() int { return 1 }\n")
	var errs bytes.Buffer
	if !reachesGPU(dir, []string{"./gpu/..."}, []string{"./..."}, &errs) ||
		errs.Len() != 0 {
		t.Errorf("the root reaches the GPU: %q", errs.String())
	}
}

// a module that cannot list fails closed to the gpu lane, as it did.
func TestAModuleThatCannotBeListedTakesTheGPULane(t *testing.T) {
	dir := goTwo(t)
	write(t, filepath.Join(dir, "azazel", "go.mod"), "module\n")
	var errs bytes.Buffer
	if !reachesGPU(dir, []string{"./azazel/gpu/..."}, []string{"./..."},
		&errs) || !strings.Contains(errs.String(), "cannot tell whether") {
		t.Errorf("a broken module: %q", errs.String())
	}
}

// a gpu pattern, given from the root, is the module's own to list when
// it is in the module, and when it takes the module in.
func TestGPUPatternsAreEachModulesOwn(t *testing.T) {
	t.Parallel()
	mods := []modules.Module{
		{Rel: "."}, {Rel: "azazel"}, {Rel: "ferruccio"}}
	gpu := []string{"./gpu/...", "./azazel/gpu", "./azazel/...", "./...",
		"example.com/g/gpu"}
	want := map[string][]string{
		".":         {"./gpu/...", "./...", "example.com/g/gpu"},
		"azazel":    {"./gpu", "./...", "./..."},
		"ferruccio": {"./..."},
	}
	for _, module := range mods {
		got := gpuPatternsOf(mods, module, gpu)
		if !reflect.DeepEqual(got, want[module.Rel]) {
			t.Errorf("%s: %q, want %q", module.Rel, got, want[module.Rel])
		}
	}
}

// a package argument goes only to the module it names: a root directory
// to the root, a nested one to its module, ./... to every module, and an
// import path to the module of the longest path that prefixes it.
func TestPackageArgumentsGoToTheModulesThatHoldThem(t *testing.T) {
	t.Parallel()
	mods := []modules.Module{
		{Rel: ".", Path: "example.com/g"},
		{Rel: "azazel", Path: "example.com/g/azazel"},
	}
	for _, each := range []struct {
		word       string
		root, nest []string
	}{
		{"./uses", []string{"./uses"}, nil},
		{"./azazel/...", nil, []string{"./..."}},
		{"./...", []string{"./..."}, []string{"./..."}},
		{"example.com/g/azazel/gpu", nil,
			[]string{"example.com/g/azazel/gpu"}},
		{"example.com/g/uses", []string{"example.com/g/uses"}, nil},
		{"all", []string{"all"}, nil},
	} {
		root := packagesOfModule(mods, mods[0], []string{each.word})
		nest := packagesOfModule(mods, mods[1], []string{each.word})
		if !reflect.DeepEqual(root, each.root) ||
			!reflect.DeepEqual(nest, each.nest) {
			t.Errorf("%s: root %q nested %q", each.word, root, nest)
		}
	}
}

// a package of the root alone is not asked of the nested module, where
// go list would refuse it and the run would take the gpu lane for want
// of an answer: the answer is the root's, with nothing said.
func TestAntiARootPackageIsNotAskedOfTheNestedModule(t *testing.T) {
	dir := goTwo(t)
	var errs bytes.Buffer
	if reachesGPU(dir, []string{"./azazel/gpu/..."}, []string{"./plain"},
		&errs) || errs.Len() != 0 {
		t.Errorf("./plain reached the GPU: %q", errs.String())
	}
}

// a nested directory is asked of its module alone, and the root, which
// has no such directory, is not asked.
func TestANestedPackageIsAskedOfItsModuleAlone(t *testing.T) {
	dir := goTwo(t)
	var errs bytes.Buffer
	if !reachesGPU(dir, []string{"./azazel/gpu/..."},
		[]string{"./azazel/uses"}, &errs) || errs.Len() != 0 {
		t.Errorf("./azazel/uses did not reach the GPU: %q", errs.String())
	}
}

// a failure in a nested module says the module; the root's own failure
// is the text it always was, to the byte.
func TestAFailureBelowTheRootNamesItsModule(t *testing.T) {
	t.Parallel()
	dir := versionedTree(t, "1.26", "1.26")
	_, err := vetted(t, dir, &asked{fail: "azazel: go vet"})
	want := "in azazel: no: azazel: go vet ./..."
	if err == nil || err.Error() != want {
		t.Errorf("nested vet: %v, want %q", err, want)
	}
	err = clean(repoAt(dir), blankConfig(), false,
		(&asked{fail: "azazel: go clean"}).run, &bytes.Buffer{})
	want = "in azazel: no: azazel: go clean ./..."
	if err == nil || err.Error() != want {
		t.Errorf("nested clean: %v, want %q", err, want)
	}
}

// anti-test: the root's failing vet and clean say what they said.
func TestAntiAFailureAtTheRootIsAsItWas(t *testing.T) {
	t.Parallel()
	dir := versionedTree(t, "1.26", "1.26")
	_, err := vetted(t, dir, &asked{fail: "root: go vet"})
	if err == nil || err.Error() != "no: root: go vet ./..." {
		t.Errorf("root vet: %v", err)
	}
	err = clean(repoAt(dir), blankConfig(), false,
		(&asked{fail: "root: go clean"}).run, &bytes.Buffer{})
	if err == nil || err.Error() != "no: root: go clean ./..." {
		t.Errorf("root clean: %v", err)
	}
}

// a tool that fails in a nested module says the module, in the finding.
func TestAHardenToolThatFailsBelowTheRootNamesItsModule(t *testing.T) {
	dir := versionedTree(t, "1.26", "1.26")
	standTools(t, "gosec", "govulncheck")
	stand := &offline{vuln: "none"}
	found, err := hardenGo(dir, stand.run)
	if err != nil || len(found) != 0 {
		t.Fatalf("%v, %v", found, err)
	}
	failing := &failsIn{dir: "azazel"}
	found, err = hardenGo(dir, failing.run)
	if err != nil || len(found) != 1 ||
		!strings.HasPrefix(found[0].Text(), "in azazel: gosec failed") {
		t.Errorf("found %v, %v", found, err)
	}
}

// failsIn is a runner that fails every call made from the directory
// named, by its base, and passes the rest.
type failsIn struct {
	dir string
}

// run is the runner.
func (stand *failsIn) run(dir, name string, _ ...string) (string, error) {
	if filepath.Base(dir) == stand.dir &&
		filepath.Base(name) == "gosec" {
		return "", errors.New("no")
	}
	return `{"Issues":[]}`, nil
}

// anti-test: a go.mod below the root that cannot be read stops neither
// the vet, which is of the root as it was, nor the hardening, which
// runs its tools at the root. the tests that follow the vet do stop,
// naming the module: a module whose tests cannot run is not checked,
// and saying so is what testing every module is for.
func TestAnUnreadableNestedGoModStopsNeitherVetNorHarden(t *testing.T) {
	dir := versionedTree(t, "1.26", "1.26")
	write(t, filepath.Join(dir, "azazel", "go.mod"), "module\n")
	got, err := vetted(t, dir, &asked{})
	if !reflect.DeepEqual(got, []string{"root: go vet ./..."}) {
		t.Errorf("vet asked %q", got)
	}
	if err == nil || !strings.Contains(err.Error(), "azazel") {
		t.Errorf("check of a tree whose azazel go.mod is unreadable "+
			"said %v, not a stop naming azazel", err)
	}
	standTools(t, "gosec", "govulncheck")
	stand := &toolsAt{}
	_, err = hardenGo(dir, stand.run)
	if err != nil || len(stand.calls) != 2 {
		t.Errorf("harden asked %q, %v", stand.calls, err)
	}
}
