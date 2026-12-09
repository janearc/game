package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// unformatted is Go that gofmt would change: a declaration on one line
// with its body.
const unformatted = "package %s\nfunc   F()  int {return 1}\n"

// formatTree is a git tree of a module with a badly formatted file
// committed, and one under a directory its .gitignore names, untracked.
func formatTree(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "format")
	gitTree(t, dir, map[string]string{
		".gitignore": "bin/\ngen/\n",
		"go.mod":     "module example.test/format\n\ngo " + goLine() + "\n",
		"a.go":       strings.Replace(unformatted, "%s", "format", 1),
	})
	write(t, filepath.Join(dir, "gen", "bad.go"),
		strings.Replace(unformatted, "%s", "gen", 1))
	return dir
}

// check formats the Go the search would read, and leaves alone a file
// under a directory git ignores: it is neither named nor rewritten.
func TestCheckFormatsOnlyWhatTheSearchWouldRead(t *testing.T) {
	freshHome(t)
	dir := formatTree(t)
	ignored := filepath.Join(dir, "gen", "bad.go")
	before, err := os.ReadFile(ignored)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := check(repoAt(dir), blankConfig(), nil, &out); err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	after, err := os.ReadFile(ignored)
	if err != nil || !bytes.Equal(before, after) ||
		strings.Contains(out.String(), "bad.go") {
		t.Errorf("the ignored file was formatted:\n%s", &out)
	}
	formatted, err := os.ReadFile(filepath.Join(dir, "a.go"))
	if err != nil || !strings.Contains(out.String(),
		"check: gofmt formatted a.go") ||
		strings.Contains(string(formatted), "func   F") {
		t.Errorf("the tracked file was not formatted:\n%s", &out)
	}
}

// formatBatches puts each file in a batch under the budget, in order,
// one alone when it is longer than the budget.
func TestFormatBatchesKeepUnderTheBudget(t *testing.T) {
	t.Parallel()
	files := []string{"aaaa.go", "bb.go", "c.go", "a/very/long/name.go"}
	got := formatBatches(files, len("aaaa.go bb.go"))
	want := [][]string{{"aaaa.go", "bb.go"}, {"c.go"},
		{"a/very/long/name.go"}}
	if len(got) != len(want) {
		t.Fatalf("batches %q, want %q", got, want)
	}
	for at := range want {
		if !slices.Equal(got[at], want[at]) {
			t.Errorf("batch %d is %q, want %q", at, got[at], want[at])
		}
	}
}
