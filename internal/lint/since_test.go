package lint_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
)

// gitIn runs git in dir, with no signing, no hooks and a name to commit
// as, and stops the test if git refuses.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	settings := []string{"-c", "user.name=since", "-c",
		"user.email=since@example.invalid", "-c", "commit.gpgsign=false",
		"-c", "core.hooksPath=" + filepath.Join(dir, "no-hooks")}
	cmd := exec.Command("git", append(settings, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
}

// committed is a repository in a new directory whose first commit holds
// the files given. the directory is returned.
func committed(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, files, nil)
	return dir
}

// commit writes the files, takes the paths away and commits it all.
func commit(t *testing.T, dir string, files map[string]string, gone []string) {
	t.Helper()
	for name, body := range files {
		writeIn(t, dir, name, body)
	}
	for _, name := range gone {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "fixture")
}

// recording puts a staticcheck first on the path that finds nothing and
// writes each pattern it is given on a line of the file it returns the
// name of. the file is not made until staticcheck is run.
func recording(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	record := filepath.Join(bin, "patterns")
	executable(t, filepath.Join(bin, "staticcheck"),
		"printf '%s\\n' \"$@\" >> "+record+"\nexit 0\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

// patternsRecorded is the patterns staticcheck was run with, or none
// when it was not run.
func patternsRecorded(t *testing.T, record string) []string {
	t.Helper()
	body, err := os.ReadFile(record)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(body))
}

// with --since only the files changed since the revision are linted: a
// finding in a file that did not change is not reported, one in a file
// added or in a file modified is, and one in a skipped path is not. the
// whole run still reports every file.
func TestRunSinceReportsOnlyChangedFiles(t *testing.T) {
	dir := committed(t, map[string]string{
		"old.md":        "old!\n",
		"changed.md":    "fine\n",
		"vendored/x.md": "fine\n",
	})
	commit(t, dir, map[string]string{
		"added.md":      "added!\n",
		"changed.md":    "changed!\n",
		"vendored/x.md": "vendored!\n",
	}, nil)
	linter := described(t, config.Ruled("exclaim"),
		config.Ruled("skip", "vendored"))
	work := repo.At(dir, repo.Exec())
	found, err := linter.RunSince(work, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	got := filesOf(found)
	if want := []string{"added.md", "changed.md"}; !slices.Equal(got, want) {
		t.Errorf("since: findings in %q, want %q", got, want)
	}
	all, err := linter.Run(work)
	want := []string{"added.md", "changed.md", "old.md"}
	if got := filesOf(all); err != nil || !slices.Equal(got, want) {
		t.Errorf("whole: findings in %q, %v, want %q", got, err, want)
	}
}

// the package rule runs for the package of each changed go file and for
// no other: not for one whose files did not change, not for a change in
// markdown, testdata or a directory the go tool leaves out, and not as
// the whole tree.
func TestRunSinceRunsStaticcheckForChangedPackages(t *testing.T) {
	record := recording(t)
	dir := committed(t, map[string]string{
		"main.go": "package main\n", "a/a.go": "package a\n",
		"b/b.go": "package b\n", "e/README.md": "fine\n",
		"testdata/t.go": "package t\n", "_x/x.go": "package x\n",
	})
	commit(t, dir, map[string]string{
		"main.go": "package main\n\nvar X int\n",
		"b/b.go":  "package b\n\nvar B int\n",
		"d/d.go":  "package d\n", "e/README.md": "changed\n",
		"testdata/t.go": "package t\n\nvar T int\n",
		"_x/x.go":       "package x\n\nvar X int\n",
	}, nil)
	_, err := described(t, config.Ruled("exclaim")).RunSince(
		repo.At(dir, repo.Exec()), "HEAD~1")
	want := []string{".", "./b", "./d"}
	if got := patternsRecorded(t, record); err != nil ||
		!slices.Equal(got, want) {
		t.Errorf("staticcheck ran for %q, %v, want %q", got, err, want)
	}
}

// anti-test: a change with no go file in it does not run staticcheck at
// all, and a file deleted since the revision is not linted or counted
// as a changed package.
func TestRunSinceSkipsDeletedFilesAndNeedsNoPackage(t *testing.T) {
	record := recording(t)
	dir := committed(t, map[string]string{
		"gone.md": "gone!\n", "gone/g.go": "package gone\n",
		"stays.md": "x\n",
	})
	commit(t, dir, map[string]string{"stays.md": "ok\n"},
		[]string{"gone.md", "gone/g.go"})
	found, err := described(t, config.Ruled("exclaim")).RunSince(
		repo.At(dir, repo.Exec()), "HEAD~1")
	if err != nil || len(found) != 0 {
		t.Errorf("findings %v, %v, want none", found, err)
	}
	if got := patternsRecorded(t, record); len(got) != 0 {
		t.Errorf("staticcheck ran for %q, want it not run", got)
	}
}

// anti-test: a revision git cannot find, and one that is an option, are
// refused by name, and nothing is linted.
func TestRunSinceRefusesARevisionItCannotUse(t *testing.T) {
	dir := committed(t, map[string]string{"a.md": "bad!\n"})
	linter := described(t, config.Ruled("exclaim"))
	for _, rev := range []string{"no-such-rev", "--output=x", ""} {
		found, err := linter.RunSince(repo.At(dir, repo.Exec()), rev)
		if err == nil || !strings.Contains(err.Error(), `"`+rev+`"`) ||
			len(found) != 0 {
			t.Errorf("%q: %v, %v", rev, found, err)
		}
	}
}
