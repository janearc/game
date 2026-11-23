package mutants_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/mutants"
)

// the fixtures of a contained run: a module with something to change and
// a test that does what a mutant's test might, so the run's world is
// what is looked at. each writes to a file under HOME or commits in a
// repository of its own.
const (
	addSource = "package m\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n"

	homeWriterTest = `package m

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWritesUnderHome(t *testing.T) {
	path := filepath.Join(os.Getenv("HOME"), "wrote-by-a-test")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}
`

	envWriterTest = `package m

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWritesItsEnvironment(t *testing.T) {
	path := filepath.Join(os.Getenv("HOME"), "environment")
	body := strings.Join(os.Environ(), "\n")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
`

	committerTest = `package m

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitsInARepository(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "f")
	git("commit", "-q", "-m", "x")
	got := strings.TrimSpace(git("log", "-1", "--format=%an <%ae>"))
	if got != "game mutants <mutants@example.invalid>" {
		t.Fatalf("the commit was by %q", got)
	}
}
`
)

// containedModule is a module of addSource and the test given.
func containedModule(t *testing.T, test string) string {
	t.Helper()
	root := moduleOf(t, map[string]string{"m.go": addSource, "m_test.go": test})
	write(t, root, "go.mod", "module m\n\ngo 1.24\n")
	return root
}

// callersHome is a home folder for the test binary, standing for the
// user's own: HOME points at it, and it holds a .gitconfig naming someone
// the run must not commit as. the shell the test binary was started from
// names the same someone, as a user's may.
func callersHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	config := "[user]\n\tname = somebody else\n\temail = else@example.invalid\n"
	write(t, home, ".gitconfig", config)
	t.Setenv("HOME", home)
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+role+"_NAME", "somebody else")
		t.Setenv("GIT_"+role+"_EMAIL", "else@example.invalid")
	}
	return home
}

// looking is what a run's own folder held when the report was settled,
// which is before the folder goes: the files in its home, and how many
// entries were in its build cache.
type looking struct {
	mu     sync.Mutex
	place  string
	home   map[string]string
	cached int
}

// look is a note of the folder the run is made in.
func look(place string) *looking {
	return &looking{place: place, home: map[string]string{}}
}

// settle reads the run's home and counts its cache.
func (seen *looking) settle(mutants.Report) {
	seen.mu.Lock()
	defer seen.mu.Unlock()
	runs, _ := os.ReadDir(seen.place)
	for _, run := range runs {
		home := filepath.Join(seen.place, run.Name(), "home")
		files, _ := os.ReadDir(home)
		for _, file := range files {
			name := file.Name()
			body, _ := os.ReadFile(filepath.Join(home, name))
			seen.home[name] = string(body)
		}
		cache := filepath.Join(seen.place, run.Name(), "gocache")
		cached, _ := os.ReadDir(cache)
		seen.cached += len(cached)
	}
}

// goTestAs runs the module's tests with go test, with the environment of
// this process and the variables given over it. it is the run's tests
// without the run's world: the anti-tests read what a mutant would have
// reached.
func goTestAs(t *testing.T, root string, set ...string) ([]byte, error) {
	t.Helper()
	cmd := exec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), append(set, "GOFLAGS=", "GOWORK=off")...)
	return cmd.CombinedOutput()
}

// a test that writes under HOME writes into the run's own home, and the
// user's is left as it was. the run's home is gone when the run is.
func TestATestThatWritesUnderHomeWritesInTheRunsOwn(t *testing.T) {
	note := placed(t)
	callers := callersHome(t)
	root := containedModule(t, homeWriterTest)
	seen := look(note.place)
	_, err := runBefore(t, context.Background(), root,
		quick(t).Settling(seen.settle))
	if err != nil {
		t.Fatal(err)
	}
	if _, wrote := seen.home["wrote-by-a-test"]; !wrote {
		t.Errorf("the run's home held %v, not the test's file", seen.home)
	}
	if _, err := os.Stat(filepath.Join(callers, "wrote-by-a-test")); err == nil {
		t.Error("the test wrote into the user's home")
	}
	if !emptied(t, note.place) {
		t.Error("the run's home outlived the run")
	}
}

// the fixture does write under HOME, so the check above can fail: run
// as the user would be, with no world, its file is in the user's home.
func TestAntiTheHomeWriterWritesWhereHomeIs(t *testing.T) {
	callers := callersHome(t)
	root := containedModule(t, homeWriterTest)
	if out, err := goTestAs(t, root); err != nil {
		t.Fatalf("the fixture failed: %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(callers, "wrote-by-a-test")); err != nil {
		t.Errorf("the fixture left nothing in the home it was given: %v", err)
	}
}

// the variables a test is given are the world's and go test's: nothing
// the caller set, and no SSH agent.
func TestATestSeesNoVariableOfTheCallers(t *testing.T) {
	note := placed(t)
	callersHome(t)
	t.Setenv("SSH_AUTH_SOCK", "/nowhere/agent.sock")
	t.Setenv("MUTANTS_THE_CALLER", "set in the caller's shell")
	// the caller's choice of go, which the world carries
	t.Setenv("GOTOOLCHAIN", "local")
	root := containedModule(t, envWriterTest)
	seen := look(note.place)
	_, err := runBefore(t, context.Background(), root,
		quick(t).Settling(seen.settle))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for line := range strings.SplitSeq(seen.home["environment"], "\n") {
		name, value, _ := strings.Cut(line, "=")
		// quick explicitly holds workers to the test runner's cap.
		if name == "GOMAXPROCS" && value != "" && value == os.Getenv("GOMAXPROCS") {
			continue
		}
		names[name] = true
	}
	for _, kept := range []string{"PATH", "HOME", "TMPDIR", "GOCACHE",
		"GOMODCACHE", "GOPATH", "GOFLAGS", "GOWORK", "GOTOOLCHAIN",
		"GIT_CONFIG_NOSYSTEM"} {
		// GOTOOLCHAIN always has a value, so it is always given
		if !names[kept] {
			t.Errorf("the test was not given %s: %v", kept, names)
		}
		delete(names, kept)
	}
	delete(names, "PWD")
	// how go fetches is the caller's go's own answer, each kept when it
	// has a value
	for _, fetching := range []string{"GOPROXY", "GOSUMDB", "GOPRIVATE",
		"GONOSUMDB", "GONOPROXY", "GOINSECURE"} {
		delete(names, fetching)
	}
	if len(names) != count.Nothing {
		t.Errorf("the test was given what the caller set or go added: %v",
			names)
	}
	if !strings.Contains(seen.home["environment"], "GOWORK=off") ||
		!strings.Contains(seen.home["environment"], "GOTOOLCHAIN=local") {
		t.Errorf("the settings were not the run's and the caller's:\n%s",
			seen.home["environment"])
	}
}

// the fixture does print the caller's variables when it is given them,
// so the check above can fail.
func TestAntiTheEnvironmentWriterSeesTheCallersVariables(t *testing.T) {
	callers := callersHome(t)
	root := containedModule(t, envWriterTest)
	out, err := goTestAs(t, root, "SSH_AUTH_SOCK=/nowhere/agent.sock")
	if err != nil {
		t.Fatalf("the fixture failed: %v: %s", err, out)
	}
	body, err := os.ReadFile(filepath.Join(callers, "environment"))
	if err != nil || !strings.Contains(string(body), "SSH_AUTH_SOCK=") {
		t.Errorf("the fixture did not print the variable it was given: %v", err)
	}
}

// a test that commits in a repository of its own does so with the
// identity of the run's .gitconfig, not the user's: its suite passes.
func TestATestThatCommitsDoesSoAsTheRunsIdentity(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	placed(t)
	callersHome(t)
	root := containedModule(t, committerTest)
	report, err := runBefore(t, context.Background(), root, quick(t))
	if err != nil {
		t.Fatal(err)
	}
	suites := report.Suites()
	if broken := report.Broken(); len(broken) != count.Nothing ||
		len(suites) != count.One {
		t.Errorf("the committing suite: broken %q, suites %d", broken,
			len(suites))
	}
	for _, outcome := range report.Outcomes() {
		if outcome.State() != "survived" {
			t.Errorf("%s is %s: %s", outcome.Mutant().Name(),
				outcome.State(), outcome.Failing())
		}
	}
}

// the fixture does fail when the identity is someone else's, so the
// check above can fail.
func TestAntiTheCommitterFailsAsSomeoneElse(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	callersHome(t)
	root := containedModule(t, committerTest)
	out, err := goTestAs(t, root)
	if err == nil || !strings.Contains(string(out), "somebody else") {
		t.Errorf("the fixture passed as the user: %v: %s", err, out)
	}
}

// the run's folder, the build cache in it too, is gone when the run is
// done. the cache held what go built while the run was on.
func TestTheRunsFolderAndItsCacheGoWhenTheRunDoes(t *testing.T) {
	note := placed(t)
	callersHome(t)
	root := containedModule(t, homeWriterTest)
	seen := look(note.place)
	_, err := runBefore(t, context.Background(), root,
		quick(t).Settling(seen.settle))
	if err != nil {
		t.Fatal(err)
	}
	if !count.Positive(seen.cached) {
		t.Error("the cache was empty while the run was on")
	}
	if !emptied(t, note.place) {
		t.Error("the run left its folder, or its cache")
	}
}

// stopped, as ctrl-c stops it, the run goes the same way: nothing of its
// folder is left, and the cache had something in it to leave.
func TestAStoppedRunLeavesNeitherFolderNorCache(t *testing.T) {
	note := placed(t)
	stub := stubGo(t)
	root := fixture(t, "")
	stub.answer(t, count.One, "ok\n", count.Nothing)
	stub.pause(t, count.Next(count.One), longPause)
	ctx, cancel := context.WithCancel(context.Background())
	go cancelOnTheSecondRun(stub, cancel)
	seen := look(note.place)
	_, err := runBefore(t, ctx, root, quick(t).Settling(seen.settle))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled run returned %v", err)
	}
	if !count.Positive(seen.cached) {
		t.Error("the cache was empty when the run was stopped")
	}
	if !emptied(t, note.place) {
		left, _ := os.ReadDir(note.place)
		t.Errorf("a stopped run left %v", left)
	}
}

// the run says first what its workers can reach, and where.
func TestTheRunSaysWhatItsWorkersCanReach(t *testing.T) {
	note := placed(t)
	callersHome(t)
	root := containedModule(t, homeWriterTest)
	told := &heard{}
	_, err := runBefore(t, context.Background(), root,
		quick(t).Telling(told.tell))
	if err != nil {
		t.Fatal(err)
	}
	if len(told.lines) == count.Nothing ||
		!strings.HasPrefix(told.lines[count.First], "environment: cleared") {
		t.Fatalf("the run began with %q", told.lines)
	}
	first := told.lines[count.First]
	for _, part := range []string{"HOME is " + note.place + "/game-mutants-",
		"/home", "GOCACHE is " + note.place + "/game-mutants-", "/gocache"} {
		if !strings.Contains(first, part) {
			t.Errorf("the first line does not say %q: %s", part, first)
		}
	}
}

// a go that cannot say where the modules are stops the run before it
// makes anything: the report says so, and the place holds nothing.
func TestAGoThatCannotSayWhereTheModulesAreIsABrokenRun(t *testing.T) {
	note := placed(t)
	bin := t.TempDir()
	script := []byte("#!/bin/sh\nexit 1\n")
	if err := os.WriteFile(filepath.Join(bin, "go"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	report, err := runBefore(t, context.Background(), fixture(t, ""), quick(t))
	if err != nil {
		t.Fatal(err)
	}
	if broken := report.Broken(); len(broken) != count.One ||
		!strings.HasPrefix(broken[count.First], "finding the module cache: ") {
		t.Errorf("broken %q", broken)
	}
	if !emptied(t, note.place) {
		t.Error("the run made folders before it knew where the modules were")
	}
}

// the run's build cache starts empty, so the first suite is not timed
// with the standard library's build in it: what its tests need is built
// before the suite is, and before any test runs.
func TestWhatTheSuiteNeedsIsBuiltBeforeItIsTimed(t *testing.T) {
	placed(t)
	stub := stubGo(t)
	root := fixture(t, "")
	stub.answer(t, count.One, "ok\n", count.Nothing)
	if _, err := runBefore(t, context.Background(), root, quick(t)); err != nil {
		t.Fatal(err)
	}
	var built, tested int
	for at, line := range stub.argv(t) {
		switch {
		case strings.HasPrefix(line, "list -deps -test -export"):
			built = at
		case strings.HasPrefix(line, "test ") && tested == count.Nothing:
			tested = at
		}
	}
	if !count.Positive(built) || built > tested {
		t.Errorf("built at %d, first test at %d: %v", built, tested,
			stub.argv(t))
	}
}
