package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/modules"
)

// the import paths of keyedModules' two packages: a of the root module,
// and the nested module's own package at its top.
const (
	keyedRoot   = "example.com/m/a"
	keyedAzazel = "example.com/azazel"
)

// keyedModules is a repository of a root module, with package a, and a
// module nested in azazel whose package is at its top; each package a
// file and a test.
func keyedModules(t *testing.T) string {
	t.Helper()
	return tree(t, map[string]string{
		"go.mod": rootGoMod, "a/a.go": "package a\n",
		"a/a_test.go":   "package a\n",
		"azazel/go.mod": azazelGoMod, "azazel/x.go": "package azazel\n",
		"azazel/x_test.go": "package azazel\n",
	})
}

// moduleListing is what go list -deps -test -json says in a module at
// dir of path: its one package, in the folder within under it, with a
// file and a test, and the test main that links it.
func moduleListing(t *testing.T, dir, modulePath, within,
	file string) string {
	t.Helper()
	mod := &keys.Mod{Path: modulePath, Dir: dir, Main: true}
	pkgPath := modulePath
	if within != modules.Root {
		pkgPath = modulePath + "/" + within
	}
	pkg := keys.Package{ImportPath: pkgPath, Module: mod,
		Dir: filepath.Join(dir, within), GoFiles: []string{file + ".go"},
		TestGoFiles: []string{file + "_test.go"}}
	main := keys.Package{ImportPath: pkgPath + ".test",
		Deps: []string{pkgPath + " [" + pkgPath + ".test]"}}
	var listed bytes.Buffer
	for _, one := range []keys.Package{pkg, main} {
		raw, err := json.Marshal(one)
		if err != nil {
			t.Fatal(err)
		}
		listed.Write(append(raw, '\n'))
	}
	return listed.String()
}

// modulesGo stands in for go in a repository of modules: each call is
// answered by the goFake of the directory it is made in, and a call
// anywhere else answers nothing.
type modulesGo map[string]*goFake

// run is the runner.
func (fakes modulesGo) run(dir, name string, args ...string) (string,
	error) {
	fake, there := fakes[dir]
	if !there {
		return "", nil
	}
	return fake.run(dir, name, args...)
}

// keyedFakes is a goFake for each module of keyedModules at root.
func keyedFakes(t *testing.T, root string) modulesGo {
	t.Helper()
	nested := filepath.Join(root, azazelRel)
	return modulesGo{
		root: {packages: moduleListing(t, root, "example.com/m", "a", "a"),
			listing: keyedRoot + " [] []\n"},
		nested: {packages: moduleListing(t, nested, keyedAzazel,
			modules.Root, "x"), listing: keyedAzazel + " [] []\n"},
	}
}

// fileAcross files a passing record for every package of every module
// under root, under its key as it is now.
func fileAcross(t *testing.T, root string, fakes modulesGo) {
	t.Helper()
	found, err := modules.Find(root)
	if err != nil {
		t.Fatal(err)
	}
	made, err := keysAcross(root, found, blankConfig(), fakes.run, false)
	if err != nil || len(made) != len(found) {
		t.Fatalf("keys %v: %v", made, err)
	}
	store := openStore(t, root)
	for _, key := range made {
		err := store.Put(evidence.Record{Key: key, Passed: true,
			Seconds: unknown, Coverage: unknown})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// nestedStale is a check --stale over keyedModules after both packages
// were filed and one file changed: what it said, and the go test calls
// the root's module and the nested one's had.
type nestedStale struct {
	said         string
	root, nested []string
}

// staleAcross files both packages, changes one file, and runs check
// --stale.
func staleAcross(t *testing.T, changed string) nestedStale {
	t.Helper()
	root := keyedModules(t)
	fakes := keyedFakes(t, root)
	fileAcross(t, root, fakes)
	change(t, root, changed, "package "+path.Base(path.Dir(changed))+
		"\n\nvar Changed = 1\n")
	var out bytes.Buffer
	err := argsCheckBy(t, root, blankConfig(), []string{"--stale"},
		fakes.run, &out)
	if err != nil {
		t.Fatalf("check --stale: %v\n%s", err, out.String())
	}
	return nestedStale{said: out.String(), root: testedRuns(fakes[root]),
		nested: testedRuns(fakes[filepath.Join(root, azazelRel)])}
}

// check --stale runs the nested package whose key moved, and leaves out
// the root's, whose key holds, naming it from the root.
func TestStaleRunsANestedPackageWhoseKeyMoved(t *testing.T) {
	t.Parallel()
	ran := staleAcross(t, "azazel/x.go")
	if len(ran.nested) != 1 || !strings.Contains(ran.nested[0],
		keyedAzazel) || ran.root != nil {
		t.Errorf("runs: azazel %q, root %q", ran.nested, ran.root)
	}
	if !strings.Contains(ran.said, "check: 1 current, not run: go "+
		"would give them from its cache (a)\n") ||
		strings.Contains(ran.said, nothingRun) {
		t.Errorf("said %q", ran.said)
	}
}

// the anti-test: a nested package whose key holds is left out, and only
// the root's package, whose key moved, runs. with the root keyed alone,
// the nested module would run whole.
func TestAntiStaleSkipsANestedPackageWhoseKeyHolds(t *testing.T) {
	t.Parallel()
	ran := staleAcross(t, "a/a.go")
	if len(ran.root) != 1 || !strings.Contains(ran.root[0], keyedRoot) ||
		ran.nested != nil {
		t.Errorf("runs: root %q, azazel %q", ran.root, ran.nested)
	}
	if !strings.Contains(ran.said, "(azazel)\n") {
		t.Errorf("said %q", ran.said)
	}
}

// status lists every module's packages in the same columns, a nested
// one named from the root.
func TestStatusListsNestedPackages(t *testing.T) {
	t.Parallel()
	root := keyedModules(t)
	fakes := keyedFakes(t, root)
	var out, errs bytes.Buffer
	err := status(repoAt(root), blankConfig(), fakes.run, &out, &errs)
	want := "" +
		"PACKAGE  STATE         LAST     COVER      COST  RAPID  " +
		"MUTATION\n" +
		"a        never tested\n" +
		"azazel   never tested\n" +
		"0 current, 0 stale, 2 never tested\n"
	if err != nil || out.String() != want || errs.Len() != 0 {
		t.Errorf("status: %v, said\n%s\nwant\n%s\nerrs %q", err,
			out.String(), want, errs.String())
	}
}

// the anti-test: a package filed under its key is current in its own
// module; with the nested module keyed apart from the filing, azazel
// would stand never tested.
func TestAntiStatusFindsANestedPackageFiled(t *testing.T) {
	t.Parallel()
	root := keyedModules(t)
	fakes := keyedFakes(t, root)
	fileAcross(t, root, fakes)
	var out bytes.Buffer
	err := status(repoAt(root), blankConfig(), fakes.run, &out,
		&bytes.Buffer{})
	if err != nil || !strings.Contains(out.String(),
		"azazel   current       passed") ||
		!strings.HasSuffix(out.String(), "2 current, 0 stale, "+
			"0 never tested\n") {
		t.Errorf("status: %v, said\n%s", err, out.String())
	}
}

// a repository with no go.mod at its root and a module nested below is
// checked: vetted and tested in the module, and not told "no go.mod".
func TestARootWithOnlyANestedModuleIsChecked(t *testing.T) {
	t.Parallel()
	root := tree(t, map[string]string{"azazel/go.mod": azazelGoMod,
		"azazel/x.go": "package azazel\n"})
	stand := &tools{}
	var out bytes.Buffer
	if err := check(repoAt(root), blankConfig(), stand.run,
		&out); err != nil {
		t.Fatalf("check: %v\n%s", err, out.String())
	}
	nested := filepath.Join(root, azazelRel)
	var vetted, tested bool
	for _, made := range stand.calls {
		vetted = vetted || made.dir == nested &&
			strings.Join(made.args, " ") == "vet ./..."
		tested = tested || made.dir == nested && made.name == "go" &&
			made.args[0] == "test"
	}
	if !vetted || !tested || strings.Contains(out.String(), "no go.mod") {
		t.Errorf("vetted %v, tested %v, said %q, calls %v", vetted, tested,
			out.String(), stand.calls)
	}
}

// the anti-test: a stack's tree, a go.work and no go.mod, is still not
// checked here, and neither is a tree with no Go at all.
func TestAntiAStackRootIsNotCheckedAsAModule(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]map[string]string{
		"stack": {"go.work": "go 1.22\n\nuse ./azazel\n",
			"azazel/go.mod": azazelGoMod},
		"empty": {"README": "nothing\n"},
	} {
		stand := &tools{}
		var out bytes.Buffer
		err := check(repoAt(tree(t, files)), blankConfig(), stand.run, &out)
		if err != nil || !strings.Contains(out.String(), "no go.mod") ||
			stand.calls != nil {
			t.Errorf("%s: %v, said %q, calls %v", name, err, out.String(),
				stand.calls)
		}
	}
}

// reach finds a nested package by its folder from the root or its path,
// and plans it in its module.
func TestReachKnowsEachPackagesModule(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	scope, err := reachScopeOf(root)
	if err != nil || scope.found == nil {
		t.Fatalf("scope %+v: %v", scope, err)
	}
	made := []keys.Key{{Package: "example.com/m/a"},
		{Package: keyedAzazel}, {Package: keyedAzazel + "/deep"}}
	for word, want := range map[string]string{"azazel": keyedAzazel,
		"./azazel/deep": keyedAzazel + "/deep", "a": "example.com/m/a",
		keyedAzazel: keyedAzazel} {
		key, err := scope.keyed(made, word)
		if err != nil || key.Package != want {
			t.Errorf("%s: %q %v, want %s", word, key.Package, err, want)
		}
	}
	if _, err := scope.keyed(made, "b"); err == nil {
		t.Error("b is a package")
	}
	module, rel := scope.moduleOf(keyedAzazel + "/deep")
	top, none := scope.moduleOf("example.com/m/a")
	if module != keyedAzazel || rel != azazelRel || top != "example.com/m" ||
		none != "" {
		t.Errorf("modules: %q %q, %q %q", module, rel, top, none)
	}
}

// the anti-test: a repository of one module is reached as it always
// was: a word is a folder under its one module, and every package is
// planned at the top.
func TestAntiReachOfOneModuleIsAtTheTop(t *testing.T) {
	t.Parallel()
	root := tree(t, map[string]string{"go.mod": rootGoMod})
	scope, err := reachScopeOf(root)
	if err != nil || scope.found != nil {
		t.Fatalf("scope %+v: %v", scope, err)
	}
	made := []keys.Key{{Package: "example.com/m/azazel"}}
	key, err := scope.keyed(made, "azazel")
	module, rel := scope.moduleOf(key.Package)
	if err != nil || key.Package != "example.com/m/azazel" ||
		module != "example.com/m" || rel != "" ||
		scope.name(key.Package) != "azazel" {
		t.Errorf("%q %v, module %q %q", key.Package, err, module, rel)
	}
}

// a file the profile names is put under the directory, from the root,
// of the module that holds it; one in no module is an error.
func TestCoveredDirNamesByTheModuleThatHoldsIt(t *testing.T) {
	t.Parallel()
	found := []modules.Module{{Rel: modules.Root, Path: "example.com/m"},
		{Rel: azazelRel, Path: keyedAzazel}}
	at, err := coveredDir(keyedAzazel+"/sub/x.go", "example.com/m", found)
	if err != nil || at != azazelRel+"/sub" {
		t.Errorf("azazel's file: %q %v", at, err)
	}
	_, err = coveredDir("example.com/other/x.go", "example.com/m", found)
	if !errors.Is(err, errInNoModule) {
		t.Errorf("a file of no module: %v", err)
	}
}

// the anti-test: with one module, a file is named under it, and one
// outside it is the error it always was.
func TestAntiCoveredDirOfOneModuleIsUnderIt(t *testing.T) {
	t.Parallel()
	at, err := coveredDir("example.com/m/a/x.go", "example.com/m", nil)
	if err != nil || at != "a" {
		t.Errorf("the module's file: %q %v", at, err)
	}
	_, err = coveredDir(keyedAzazel+"/x.go", "example.com/m", nil)
	if err == nil || !strings.Contains(err.Error(), "not in module") {
		t.Errorf("a file outside: %v", err)
	}
}
