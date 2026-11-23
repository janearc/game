package main

// go's own test cache, run for real: the cover tests in this package
// stand in for go, and cannot say whether go keeps one result for each
// rapid count. these run go, in a module and a cache of their own under
// t.TempDir(), through the words testGroup.command gives. rapid is not
// involved: the point is what go caches.

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// cacheModule is a module of one package, probe, that reads rapid's
// variable as it starts, as rapid does, and one test. body is the test's.
func cacheModule(t *testing.T, body string) string {
	t.Helper()
	return tree(t, map[string]string{
		"go.mod": "module probe.test/m\n\ngo 1.21\n",
		"probe/probe.go": "package probe\n\nimport \"os\"\n\n" +
			"var Seen = os.Getenv(\"" + rapidVariable + "\")\n",
		"m_test.go": "package m\n\nimport (\n\t\"fmt\"\n\t\"os\"\n" +
			"\t\"testing\"\n\n\t\"probe.test/m/probe\"\n)\n\n" +
			"func TestSees(t *testing.T) {\n" + body + "}\n",
	})
}

// seesBoth prints the variable read in the test and read at start-up.
const seesBoth = "\tfmt.Printf(\"in test: %q init: %q\\n\", " +
	"os.Getenv(\"" + rapidVariable + "\"), probe.Seen)\n"

// seesInit prints only what the imported package read at start-up. the
// test itself reads nothing, so go has no read of the variable to key on.
const seesInit = "\t_ = os.Args\n\tfmt.Printf(\"init: %q\\n\", probe.Seen)\n"

// goTestAt runs go test in dir through the words a group of that many
// checks is given, with -v added so the test's line is said, and go's
// cache under cache. it says what go said. go is the first on PATH,
// with its toolchain left alone: the module asks for go 1.21.
func goTestAt(t *testing.T, dir, cache string, checks int,
	words func(program string, args []string) []string) string {
	t.Helper()
	group := testGroup{name: "probe", packages: []string{"./..."},
		checks: checks}
	program, args := group.command(false, false)
	args = words(program, args)
	child := exec.Command(program, args...)
	child.Dir = dir
	child.Env = append(os.Environ(), "GOCACHE="+cache, "GOWORK=off",
		"GOTOOLCHAIN=local", "GOFLAGS=", "GOPATH="+t.TempDir())
	said, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", program, args, err, said)
	}
	return string(said)
}

// verbose is words with -v after go test, and nothing else changed.
func verbose(program string, args []string) []string {
	at := slices.Index(args, "test")
	return slices.Insert(slices.Clone(args), at+1, "-v")
}

// unlinkedWords is verbose, less the -ldflags word.
func unlinkedWords(program string, args []string) []string {
	return slices.DeleteFunc(verbose(program, args), func(arg string) bool {
		return strings.HasPrefix(arg, "-ldflags=")
	})
}

// needGo skips the test when there is no go to run, and says so.
func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go on PATH: ", err)
	}
}

// cached is whether go answered from its cache.
func cached(said string) bool { return strings.Contains(said, "(cached)") }

// go keeps one cached result for each rapid count, as command's words
// ask: a second run at the same count is cached, a new count is not, and
// going back to a count seen before is cached again.
func TestGoKeepsOneCachedResultForEachRapidCount(t *testing.T) {
	needGo(t)
	dir, cache := cacheModule(t, seesBoth), t.TempDir()
	for _, step := range []struct {
		checks int
		cached bool
	}{
		{10, false}, {10, true}, {500, false}, {500, true}, {10, true},
	} {
		said := goTestAt(t, dir, cache, step.checks, verbose)
		want := "in test: \"" + strconv.Itoa(step.checks) + "\""
		if cached(said) != step.cached || !strings.Contains(said, want) {
			t.Errorf("at %d: cached %v, want %v, want %q in:\n%s",
				step.checks, cached(said), step.cached, want, said)
		}
	}
}

// the anti-test, and why the link flag is there: a package that reads the
// variable as it starts, as rapid does, and a test that reads nothing.
// without -ldflags go is asked for 500 and answers from its cache with
// the pass taken at 10. with it, 500 runs again and the package saw 500.
func TestWithoutTheLinkFlagGoGivesBackTheOldCount(t *testing.T) {
	needGo(t)
	for _, linked := range []bool{false, true} {
		dir, cache := cacheModule(t, seesInit), t.TempDir()
		words := unlinkedWords
		if linked {
			words = verbose
		}
		first := goTestAt(t, dir, cache, 10, words)
		second := goTestAt(t, dir, cache, 500, words)
		if cached(first) || !strings.Contains(first, "init: \"10\"") {
			t.Errorf("linked %v: first run at 10: %s", linked, first)
		}
		if linked {
			if cached(second) || !strings.Contains(second, "init: \"500\"") {
				t.Errorf("linked: at 500 go said:\n%s", second)
			}
			continue
		}
		if !cached(second) || !strings.Contains(second, "init: \"10\"") {
			t.Errorf("unlinked: at 500 go said:\n%s", second)
		}
	}
}
