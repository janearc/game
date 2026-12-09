package lint_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lint"
	"github.com/janearc/game/internal/repo"
)

// logging puts a staticcheck first on the path that says a finding in
// azazel and one in the root's module, none in ferruccio, and writes the
// directory and the patterns of each run on a line of the file it
// returns the name of.
func logging(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "runs")
	executable(t, filepath.Join(bin, "staticcheck"),
		"here=$(basename \"$PWD\")\n"+
			"echo \"$here $*\" >> "+log+"\n"+
			"case \"$here\" in\n"+
			"azazel) echo 'x.go:3:1: azazel thing (SA1)'; exit 1;;\n"+
			"ferruccio) exit 0;;\n"+
			"*) echo 'r.go:1:1: root thing (SA1)'; exit 1;;\n"+
			"esac\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// runsLogged is the lines of the log, or none when it was not made.
func runsLogged(t *testing.T, log string) []string {
	t.Helper()
	body, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(body)), "\n")
}

// moduled is a directory of three modules: the root's, azazel and
// ferruccio, each with a go.mod and no source.
func moduled(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, rel := range []string{"go.mod", "azazel/go.mod",
		"ferruccio/go.mod"} {
		writeIn(t, dir, rel, "module example.test/m\n\ngo 1.27\n")
	}
	return dir
}

// staticcheck runs once in each module, from the module's directory, and
// says a finding in azazel from the root, so a person in azazel hears it
// and one in ferruccio does not.
func TestStaticcheckRunsOnceInEachModuleAndRootsItsFindings(t *testing.T) {
	log := logging(t)
	dir := moduled(t)
	found, err := (lint.Lint{}).Run(at(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Base(dir) + " ./...", "azazel ./...",
		"ferruccio ./..."}
	if got := runsLogged(t, log); !slices.Equal(got, want) {
		t.Errorf("staticcheck ran %q, want %q", got, want)
	}
	var said []string
	for _, one := range found {
		said = append(said, one.Text())
	}
	if !slices.Equal(said, []string{"r.go:1:1: root thing (SA1)",
		"azazel/x.go:3:1: azazel thing (SA1)"}) {
		t.Errorf("findings %q", said)
	}
	if got := lint.InScope(found, "azazel"); len(got) != 1 ||
		!strings.HasPrefix(got[0].Text(), "azazel/x.go:3:1") {
		t.Errorf("in azazel: %v", got)
	}
	if got := lint.InScope(found, "ferruccio"); len(got) != 0 {
		t.Errorf("in ferruccio: %v", got)
	}
}

// the skip lines read a finding in a nested module by its path from the
// root.
func TestSkipReadsANestedModulesStaticcheckFindingsFromTheRoot(t *testing.T) {
	logging(t)
	found, err := described(t, config.Ruled("skip", "azazel")).Run(
		at(t, moduled(t)))
	if err != nil || len(found) != 1 ||
		!strings.HasPrefix(found[0].Text(), "r.go:1:1") {
		t.Errorf("skip azazel: %v, %v", found, err)
	}
}

// anti-test: one module has staticcheck run once, and its findings say
// their files as staticcheck did.
func TestAntiOneModuleHasStaticcheckRunOnce(t *testing.T) {
	log := logging(t)
	dir := goFixture(t)
	found, err := (lint.Lint{}).Run(at(t, dir))
	want := []string{filepath.Base(dir) + " ./..."}
	if got := runsLogged(t, log); err != nil || !slices.Equal(got, want) ||
		len(found) != 1 || found[0].Text() != "r.go:1:1: root thing (SA1)" {
		t.Errorf("ran %q, %v, found %v", got, err, found)
	}
}

// with one changed go file in each of two modules, staticcheck runs
// twice, each with patterns written from its own module.
func TestRunSinceRunsEachModuleWithItsOwnPatterns(t *testing.T) {
	log := logging(t)
	dir := committed(t, map[string]string{
		"go.mod": "module example.test/r\n\ngo 1.27\n", "a/a.go": "package a\n",
		"azazel/go.mod": "module example.test/r/azazel\n\ngo 1.27\n",
		"azazel/b/b.go": "package b\n", "azazel/z.go": "package z\n",
	})
	commit(t, dir, map[string]string{
		"a/a.go": "package a\n\nvar A int\n", "azazel/b/b.go": "package b\n\nvar B int\n",
		"azazel/z.go": "package z\n\nvar Z int\n",
	}, nil)
	_, err := (lint.Lint{}).RunSince(repo.At(dir, repo.Exec()), "HEAD~1")
	want := []string{filepath.Base(dir) + " ./a", "azazel . ./b"}
	if got := runsLogged(t, log); err != nil || !slices.Equal(got, want) {
		t.Errorf("staticcheck ran %q, %v, want %q", got, err, want)
	}
}

// anti-test: a change in one module runs that module alone, and a go
// file in no module runs nothing.
func TestRunSinceRunsOnlyTheModulesThatChanged(t *testing.T) {
	log := logging(t)
	dir := committed(t, map[string]string{
		"azazel/go.mod": "module example.test/azazel\n\ngo 1.27\n",
		"azazel/b/b.go": "package b\n", "other/o.go": "package o\n",
	})
	commit(t, dir, map[string]string{
		"azazel/b/b.go": "package b\n\nvar B int\n",
		"other/o.go":    "package o\n\nvar O int\n",
	}, nil)
	_, err := (lint.Lint{}).RunSince(repo.At(dir, repo.Exec()), "HEAD~1")
	if got := runsLogged(t, log); err != nil ||
		!slices.Equal(got, []string{"azazel ./b"}) {
		t.Errorf("staticcheck ran %q, %v", got, err)
	}
}

// failingIn puts a staticcheck first on the path that fails, with
// nothing to say, in the directory named and finds nothing elsewhere.
func failingIn(t *testing.T, name string) {
	t.Helper()
	bin := t.TempDir()
	executable(t, filepath.Join(bin, "staticcheck"),
		"[ \"$(basename \"$PWD\")\" = "+name+" ] && exit 2\nexit 0\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// a staticcheck that fails in a nested module says the module, and the
// anti-test: one that fails at the root says what it always said.
func TestAStaticcheckThatFailsBelowTheRootNamesItsModule(t *testing.T) {
	failingIn(t, "azazel")
	found, err := (lint.Lint{}).Run(at(t, moduled(t)))
	if err != nil || len(found) != 1 || found[0].Text() !=
		"in azazel: staticcheck failed; findings may be incomplete" {
		t.Errorf("nested: %v, %v", found, err)
	}
	dir := moduled(t)
	failingIn(t, filepath.Base(dir))
	found, err = (lint.Lint{}).Run(at(t, dir))
	if err != nil || len(found) != 1 || found[0].Text() !=
		"staticcheck failed; findings may be incomplete" {
		t.Errorf("root: %v, %v", found, err)
	}
}

// anti-test: a go.mod that cannot be read is no stop. staticcheck runs at
// the root, for the whole tree and for the changed files, and what it
// says is the findings.
func TestAGoModThatCannotBeReadIsAFindingNotAnError(t *testing.T) {
	log := logging(t)
	dir := t.TempDir()
	if err := os.Symlink("go.mod", filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	found, err := (lint.Lint{}).Run(at(t, dir))
	want := []string{filepath.Base(dir) + " ./..."}
	if got := runsLogged(t, log); err != nil || len(found) != 1 ||
		!slices.Equal(got, want) {
		t.Errorf("ran %q, %v, found %v", got, err, found)
	}
}
