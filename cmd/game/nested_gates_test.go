package main

// a tree whose only modules are nested, with no go.mod and no go.work at
// its root, is Go by check's rule, and every verb that asks so treats it
// as Go: verify checks it, a laned verb takes the suite lane, clean
// cleans each module.

import (
	"bytes"
	"maps"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// nestedPair is a git tree of two nested modules of one passing test
// each, and no go.mod or go.work at its root.
func nestedPair(t *testing.T) repo.Repo {
	t.Helper()
	files := map[string]string{".gitignore": "bin/\n"}
	maps.Copy(files, nestedOnly("left", "example.test/left"))
	maps.Copy(files, nestedOnly("right", "example.test/right"))
	return gitTree(t, filepath.Join(t.TempDir(), "pair"), files)
}

// verify of nested modules alone runs the check, and tells the coverage
// its tests gave.
func TestVerifyChecksNestedModulesAlone(t *testing.T) {
	freshHome(t)
	var out bytes.Buffer
	err := verifyWith(nestedPair(t), blankConfig(), nil, &out)
	said := out.String()
	if err != nil || !strings.Contains(said,
		`"step":"check","state":"ok"`) ||
		!strings.Contains(said, `"statements":`) {
		t.Errorf("verify of nested modules: %v\n%s", err, said)
	}
}

// a laned verb in a tree of nested modules alone takes the suite lane:
// with none to take, it is refused before it runs.
func TestALanedVerbTakesTheSuiteLaneForNestedModules(t *testing.T) {
	home := freshHome(t)
	blocked(t, lanesUnder(t, home))
	verb := inTestsLane(neverRun{t: t}.run)
	err := verb(nestedPair(t), gamed(t, "name x"), pzm.Call{})
	if err == nil || !strings.Contains(err.Error(),
		"joining the tests queue") {
		t.Errorf("a laned verb of nested modules: %v", err)
	}
}

// clean cleans each nested module of a tree with none at its root.
func TestCleanCleansNestedModulesAlone(t *testing.T) {
	t.Parallel()
	here := nestedPair(t)
	want := []string{here.Path("left"), here.Path("right")}
	if got := cleanable(here); !reflect.DeepEqual(got, want) {
		t.Errorf("cleaned %q, want %q", got, want)
	}
}
