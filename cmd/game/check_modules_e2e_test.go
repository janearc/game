package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// twoModules is a repository of two modules, each a package with a test
// that runs all of it. the nested module's path is not under the root's.
var twoModules = map[string]string{
	"go.mod": "module example.com/root\n\ngo 1.22\n",
	"a/a.go": "// Package a doubles.\npackage a\n\n" +
		"// Twice is n twice.\nfunc Twice(n int) int { return n + n }\n",
	"a/a_test.go": "package a\n\nimport \"testing\"\n\n" +
		"func TestTwice(t *testing.T) {\n\tif Twice(2) != 4 {\n" +
		"\t\tt.Fail()\n\t}\n}\n",
	"azazel/go.mod": "module example.com/azazel\n\ngo 1.22\n",
	"azazel/x.go": "// Package azazel halves.\npackage azazel\n\n" +
		"// Half is n halved.\nfunc Half(n int) int { return n / 2 }\n",
	"azazel/x_test.go": "package azazel\n\nimport \"testing\"\n\n" +
		"func TestHalf(t *testing.T) {\n\tif Half(4) != 2 {\n" +
		"\t\tt.Fail()\n\t}\n}\n",
}

// check, with real go over a tree of two modules, runs both modules'
// tests, holds both to the floor, and leaves one merged profile at the
// root naming files of both, and nothing under the nested module.
func TestCheckTestsEveryModuleForReal(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go over a tree of two modules")
	}
	root := tree(t, twoModules)
	var out bytes.Buffer
	if err := check(repoAt(root), gamed(t, "cover 100"), nil,
		&out); err != nil {
		t.Fatalf("check: %v\n%s", err, out.String())
	}
	merged, err := os.ReadFile(filepath.Join(root, goProfile))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"example.com/root/a/a.go",
		"example.com/azazel/x.go"} {
		if !strings.Contains(string(merged), file) {
			t.Errorf("%s is not in the merged profile:\n%s", file, merged)
		}
	}
	_, err = os.Stat(filepath.Join(root, "azazel", "bin"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the nested module has a bin: %v", err)
	}
}

// thirdOfX is azazel's file of twoModules with a function added.
const thirdOfX = "// Package azazel halves.\npackage azazel\n\n" +
	"// Half is n halved.\nfunc Half(n int) int { return n / 2 }\n\n" +
	"// Third is n a third.\nfunc Third(n int) int { return n / 3 }\n"

// check --stale, with real go over a tree of two modules: a run files
// both packages, the next runs neither, and after a change to the nested
// module's file only that module's package runs, the root's left out.
func TestCheckStaleRunsOnlyTheChangedModuleForReal(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go over a tree of two modules, three times")
	}
	root := tree(t, twoModules)
	stale := func() string {
		t.Helper()
		var out bytes.Buffer
		err := checkWith(repoAt(root), blankConfig(), nil, &out,
			coverAsk{stale: true})
		if err != nil {
			t.Fatalf("check --stale: %v\n%s", err, out.String())
		}
		return out.String()
	}
	if first := stale(); strings.Contains(first, "not run") {
		t.Fatalf("the first run left a package out:\n%s", first)
	}
	second := stale()
	if !strings.Contains(second, "check: 2 current, not run: go would "+
		"give them from its cache (a, azazel)\n"+nothingRun) {
		t.Fatalf("the second run ran something:\n%s", second)
	}
	err := os.WriteFile(filepath.Join(root, "azazel", "x.go"),
		[]byte(thirdOfX), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	third := stale()
	if !strings.Contains(third, "check: 1 current, not run: go would "+
		"give them from its cache (a)\n") ||
		!strings.Contains(third, "ok  \texample.com/azazel") ||
		strings.Contains(third, "example.com/root/a") {
		t.Errorf("the third run:\n%s", third)
	}
}
