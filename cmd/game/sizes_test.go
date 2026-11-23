package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
)

// sizeOf counts the lines and o200k tokens of what git tracks as it is
// on disk: code, tests and markdown apart, all text together, binary
// files, links, untracked files and files gone from disk not at all.
func TestSizeOfCountsWhatGitTracks(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "m")
	gitTree(t, dir, map[string]string{
		"a.go":       "package a\n",
		"a_test.go":  "package a\n\n// a\n",
		"README.md":  "# a\n\nhello\n",
		"notes.txt":  "<|endoftext|>\n",
		"blob.bin":   "x\x00y\n",
		"gone.txt":   "soon gone\n",
		"sub/b.go":   "package a\n",
		"sub/c.text": "",
	})
	if err := os.Symlink("a.go", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	gitAt(t, dir, "add", "link")
	gitAt(t, dir, "commit", "-q", "-m", "link")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "loose.go"), "x\n")
	enc, err := o200k()
	if err != nil {
		t.Fatal(err)
	}
	sized, err := sizeOf(dir, enc)
	if err != nil {
		t.Fatal(err)
	}
	if sized.code != 2 || sized.tests != 3 || sized.markdown != 3 ||
		sized.text != 9 {
		t.Errorf("lines: %+v", sized)
	}
	// the special token's text is seven tokens of text, not one token
	want := "README.md 5|a.go 3|a_test.go 6|notes.txt 7|sub/b.go 3|" +
		"sub/c.text 0"
	var got []string
	for _, file := range sized.files {
		got = append(got, file.path+" "+thousands(file.tokens))
	}
	if strings.Join(got, "|") != want || sized.tokens != 24 {
		t.Errorf("tokens %d: %s\nwant %s", sized.tokens,
			strings.Join(got, "|"), want)
	}
	if _, err := sizeOf(t.TempDir(), enc); err == nil {
		t.Error("a directory git does not know was sized")
	}
}

// a count has its thousands marked, and a row of the table is eighty
// columns at most, a dash where there is nothing to divide.
func TestASizeLineIsEightyColumns(t *testing.T) {
	t.Parallel()
	for number, want := range map[int]string{0: "0", 999: "999",
		1000: "1,000", 1234567: "1,234,567"} {
		if got := thousands(number); got != want {
			t.Errorf("thousands(%d) = %q", number, got)
		}
	}
	// the widest each column is laid out for
	big := size{code: 999999, tests: 999999, markdown: 999999,
		text: 999999, tokens: 99999999, covered: 1, statements: 3}
	line := sizeLine("libtheme-css", big)
	if len(line) != 81 || !strings.Contains(line, " 1.00  33.3% ") {
		t.Errorf("%d columns: %q", len(line)-1, line)
	}
	if len(sizesHeading) != 80 {
		t.Errorf("the heading is %d columns", len(sizesHeading))
	}
	empty := sizeLine("x", size{})
	if !strings.Contains(empty, " 0          -      - ") {
		t.Errorf("nothing to divide: %q", empty)
	}
}

// tellSizes says a row for each member placed, a total, and what the
// tokens are, and keeps the table and each file's tokens under bin/stack;
// a member never placed has no row, and one git cannot list says so.
func TestTellSizesKeepsTheTableAndEachFilesTokens(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	gitTree(t, filepath.Join(work, "a"), map[string]string{
		"a.go": "package a\n",
	})
	if err := os.MkdirAll(filepath.Join(work, "loose"), folderMode); err != nil {
		t.Fatal(err)
	}
	members := []sizing{
		{name: "a", covered: 1, statements: 4},
		{name: "loose"},
		{name: "never"},
	}
	var out bytes.Buffer
	if err := tellSizes(&out, root, members, work); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(filepath.Join(root, "bin", "stack",
		"sizes.txt"))
	said := out.String()
	if err != nil || string(kept) != said {
		t.Errorf("kept %q, %v; said %q", kept, err, said)
	}
	for _, want := range []string{sizesHeading + "\na  ",
		" 25.0%            3\n", "\nloose         not sized: ",
		"\ntotal  ", "\n\n" + sizesFoot} {
		if !strings.Contains(said, want) {
			t.Errorf("said lacks %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, "never") {
		t.Errorf("a member never placed has a row:\n%s", said)
	}
	files, err := os.ReadFile(filepath.Join(root, "bin", "stack",
		"tokens.txt"))
	if err != nil || string(files) !=
		"o200k tokens  file, by member\n           3  a/a.go\n" {
		t.Errorf("tokens.txt %q, %v", files, err)
	}
	// a file where bin/stack should be: it cannot be made, and it says so
	if err := tellSizes(&out, filepath.Join(root, "work", "a",
		"a.go"), members, work); err == nil {
		t.Error("bin/stack could not be made, and nothing said so")
	}
}

// what keepSizes cannot write it says: either file, or bin/stack.
func TestKeepSizesSaysWhatItCouldNotWrite(t *testing.T) {
	t.Parallel()
	if asRoot() {
		t.Skip("root writes every file")
	}
	root := t.TempDir()
	kept := filepath.Join(root, "bin", "stack")
	if err := keepSizes(root, "t", "f"); err != nil {
		t.Fatal(err)
	}
	readOnly := os.FileMode(0o444)
	for _, name := range []string{"tokens.txt", "sizes.txt"} {
		path := filepath.Join(kept, name)
		if err := os.Chmod(path, readOnly); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, ownerWrites) })
		if err := keepSizes(root, "t", "f"); err == nil {
			t.Errorf("%s could not be written, and nothing said so", name)
		}
	}
	file := filepath.Join(root, "file")
	write(t, file, "")
	if err := keepSizes(file, "t", "f"); err == nil {
		t.Error("bin/stack could not be made, and nothing said so")
	}
}

// coveringChild is a stand-in for game verify that says its tests ran
// this many statements of that many.
type coveringChild struct{ covered, statements int }

// child is the stand-in as a member's child.
func (stand coveringChild) child(string) *exec.Cmd {
	return exec.Command("sh", "-c", fmt.Sprintf(
		`echo '{"step":"cover","state":"ok","covered":%d,"statements":%d}'; `+
			`echo '{"step":"lint","state":"ok"}'`,
		stand.covered, stand.statements,
	))
}

// build stack says each member's size after the members, with the
// coverage its child told, and keeps the table; the build is not failed
// by it, and a member's coverage is its own.
func TestBuildStackSaysEachMembersSizeAndCoverage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gitTree(t, filepath.Join(dir, "a"), map[string]string{
		"a.go": "package a\n", ".game": "name a\n",
	})
	cfg := gamed(t, "stack a main")
	var out bytes.Buffer
	err := argsBuildStack(t, repoAt(dir), cfg, []string{"--here"}, &out,
		coveringChild{covered: count.One, statements: 4}.child)
	said := out.String()
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	table, _, _ := strings.Cut(said, "stack: 1 of 1 built clean")
	for _, want := range []string{sizesHeading + "\na  ", " 25.0% ",
		"\ntotal  ", sizesFoot} {
		if !strings.Contains(table, want) {
			t.Errorf("the build lacks %q:\n%s", want, said)
		}
	}
	kept, err := os.ReadFile(filepath.Join(dir, "bin", "stack", "sizes.txt"))
	if err != nil || !strings.HasPrefix(string(kept), sizesHeading+"\n") {
		t.Errorf("sizes.txt: %q, %v", kept, err)
	}
}

// the anti-test: a build whose sizes cannot be kept, with a file where
// bin should be, still succeeds, and says that the report failed.
func TestBuildStackSucceedsWhenItsSizesCannotBeKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gitTree(t, filepath.Join(dir, "a"), map[string]string{
		"a.go": "package a\n", ".game": "name a\n",
	})
	write(t, filepath.Join(dir, "bin"), "")
	cfg := gamed(t, "stack a main")
	var out bytes.Buffer
	err := argsBuildStack(t, repoAt(dir), cfg, []string{"--here"}, &out,
		coveringChild{covered: count.One, statements: 4}.child)
	said := out.String()
	if err != nil || !strings.Contains(said, "stack: 1 of 1 built clean") ||
		!strings.Contains(said, "stack: the sizes report failed: ") {
		t.Errorf("%v\n%s", err, said)
	}
}

// the rows of a build become the members to size, by name, with the
// coverage each said and none for one that said none.
func TestSizingOfIsEachRowByName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"a", "b"} {
		gitTree(t, filepath.Join(dir, name), map[string]string{
			".game": "name " + name + "\n"})
	}
	cfg := gamed(t, "stack a main", "stack b main")
	var out bytes.Buffer
	err := argsBuildStack(t, repoAt(dir), cfg, []string{"--here"}, &out,
		mixedCover{}.child)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	var tellsA, tellsB bool
	for _, line := range strings.Split(out.String(), "\n") {
		tellsA = tellsA || strings.HasPrefix(line, "a ") &&
			strings.Contains(line, " 50.0% ")
		tellsB = tellsB || strings.HasPrefix(line, "b ") &&
			strings.Contains(line, "      - ")
	}
	if !tellsA || !tellsB {
		t.Errorf("a with a half, b with none: %v %v\n%s", tellsA, tellsB,
			out.String())
	}
}

// mixedCover is a child that says a half covered for a and says nothing of
// coverage for b.
type mixedCover struct{}

// child is the stand-in as a member's child.
func (mixedCover) child(dir string) *exec.Cmd {
	if filepath.Base(dir) == "a" {
		return coveringChild{covered: count.One,
			statements: count.Next(count.One)}.child(dir)
	}
	return lintChild{}.child(dir)
}
