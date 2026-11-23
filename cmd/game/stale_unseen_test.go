package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
)

// unseenModule is a module outside testedTree that has no version, as
// another module of a go.work is.
const unseenModule = "ext.example/out"

// linkingUnseen is a goFake for testedTree at dir whose package name
// links a package of unseenModule, outside the tree with no version.
func linkingUnseen(t *testing.T, dir, name string) *goFake {
	t.Helper()
	fake := testedFake(t, dir)
	var listed bytes.Buffer
	decoder := json.NewDecoder(strings.NewReader(fake.packages))
	for decoder.More() {
		var pkg keys.Package
		if err := decoder.Decode(&pkg); err != nil {
			t.Fatal(err)
		}
		if pkg.ImportPath == testedModule+"/"+name+".test" {
			pkg.Deps = append(pkg.Deps, unseenModule)
		}
		raw, err := json.Marshal(pkg)
		if err != nil {
			t.Fatal(err)
		}
		listed.Write(append(raw, '\n'))
	}
	raw, err := json.Marshal(keys.Package{ImportPath: unseenModule,
		Dir: "/outside/out", GoFiles: []string{"out.go"},
		Module: &keys.Mod{Path: unseenModule, Dir: "/outside"}})
	if err != nil {
		t.Fatal(err)
	}
	listed.Write(append(raw, '\n'))
	fake.packages = listed.String()
	return fake
}

// a package whose key links a module outside the tree with no version
// runs under --stale though a pass is filed under its key, and is not
// counted among those not run.
func TestStaleRunsAPackageThatLinksAnUnseenModule(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := linkingUnseen(t, dir, "c")
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	if !keyOf(t, dir, cfg, fake, false, "c").Unversioned() {
		t.Fatal("c does not link the unseen module")
	}
	out, err := staleCheck(t, dir, cfg, fake)
	runs := testedRuns(fake)
	if err != nil || len(runs) != count.One ||
		!strings.HasSuffix(runs[count.First], " example.com/m/c") ||
		out != "check: 2 current, not run: go would give them from its "+
			"cache (a, b)\n" {
		t.Errorf("%v, said %q, runs %q", err, out, runs)
	}
}

// anti-test: the same passes with the module versioned, or not linked,
// skip every package.
func TestAntiStaleSkipsWhenNoModuleIsUnseen(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	out, err := staleCheck(t, dir, cfg, fake)
	if err != nil || testedRuns(fake) != nil ||
		!strings.Contains(out, "3 current, not run") {
		t.Errorf("%v, said %q, runs %q", err, out, testedRuns(fake))
	}
}

// status shows the record of such a package and says that its standing
// is not to be trusted, widening the state column for every line, and
// counts them on the last line.
func TestStatusMarksAPackageThatLinksAnUnseenModule(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := linkingUnseen(t, dir, "c")
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	out, errs, err := statusOf(t, dir, cfg, fake)
	if err != nil || errs != "" {
		t.Fatalf("%v, said %q", err, errs)
	}
	want := "PACKAGE  STATE                   LAST     COVER      " +
		"COST  RAPID  MUTATION\n" +
		"a        current                 passed       -         -  " +
		"rapid  -\n" +
		"b        current                 passed       -         -  " +
		"       -\n" +
		"c        current, unseen module  passed       -         -  " +
		"       -\n" +
		"3 current, 0 stale, 0 never tested; 1 with a linked module " +
		"whose edits are not seen, which check --stale always runs\n"
	if out != want {
		t.Errorf("said\n%s\nwant\n%s", out, want)
	}
}

// anti-test: with no such module no line is marked, the columns are as
// they were, and the last line counts none.
func TestAntiStatusMarksNothingWhenNoModuleIsUnseen(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := staleCfg(t)
	filedAll(t, dir, cfg, fake)
	out, _, err := statusOf(t, dir, cfg, fake)
	if err != nil || strings.Contains(out, "unseen") ||
		!strings.HasPrefix(out, "PACKAGE  STATE         LAST") ||
		!strings.HasSuffix(out, "3 current, 0 stale, 0 never tested\n") {
		t.Errorf("%v, said\n%s", err, out)
	}
}
