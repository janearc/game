package reach

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
)

// work is where a collection builds its binary and keeps its profiles,
// under the repository. it is removed when the collection ends.
const work = "bin/.reach"

// folderMode is the mode of the folders a collection makes.
const folderMode = 0o755

// Plan is one package's collection, as the caller asks for it.
type Plan struct {
	// Root is the repository, and Dir its absolute path.
	Root *os.Root
	Dir  string
	// Module is the path of the package's module, and Rel the module's
	// directory under Dir, slash separated: empty or "." for the module
	// at the top. the build runs there, so its -coverpkg=./... is the
	// module's own packages.
	Module string
	Rel    string
	// Key is the package's test key; it names the package and its
	// source.
	Key keys.Key
	// Env is NAME=value for go and the test binary; Flags are go test's
	// words for the build. both are as check runs the package.
	Env, Flags []string
	// Workers is how many tests run at once; fewer than one is one.
	Workers int
	// Timeout is how long one test may run.
	Timeout time.Duration
	// Clock is the time now.
	Clock func() time.Time
}

// Collect builds the package's test binary once with coverage of the
// whole module, runs each of its tests alone, and gives what each
// reached and what the source was. a test it cannot answer for is
// filed as reaching everything.
func Collect(run Runner, plan Plan) (Coverage, Source, error) {
	started := plan.Clock()
	hashes, where, err := read(plan.Root.FS(), plan.Key)
	if err != nil {
		return Coverage{}, Source{}, err
	}
	scratch := path.Join(work, plan.Key.Sum)
	err = plan.Root.RemoveAll(scratch)
	if err == nil {
		err = plan.Root.MkdirAll(scratch, folderMode)
	}
	if err != nil {
		return Coverage{}, Source{}, err
	}
	defer plan.Root.RemoveAll(scratch)
	binary := plan.abs(path.Join(scratch, "package.test"))
	rel := packageDir(plan.Module, plan.Key.Package)
	build := append([]string{"test", "-c", "-cover", "-coverpkg=./...",
		"-o", binary}, plan.Flags...)
	_, err = plan.with(run, plan.moduleDir(), plan.Env, "go",
		append(build, packageArg(rel))...)
	if err != nil {
		return Coverage{}, Source{}, fmt.Errorf("reach: build: %w", err)
	}
	pkgDir := plan.abs(path.Join(plan.Rel, rel))
	listed, err := plan.with(run, pkgDir, plan.Env, binary,
		"-test.list", ".")
	if err != nil {
		return Coverage{}, Source{}, fmt.Errorf("reach: list: %w", err)
	}
	names, left := split(listed)
	child := plan.toolchain(run)
	batch := runs{plan: plan, run: run, binary: binary, dir: pkgDir,
		scratch: scratch, hashes: hashes, where: where, child: child}
	tests, measured := batch.all(names)
	priced(tests, plan.plain(run, rel))
	cov := Coverage{Package: plan.Key.Package, Sum: plan.Key.Sum,
		Tests: tests, Left: left, Measured: sortedSet(measured)}
	cov.When = plan.Clock()
	cov.Seconds = cov.When.Sub(started).Seconds()
	return cov, Source{Key: plan.Key, Hashes: hashes}, nil
}

// abs is a path under the repository as an absolute one.
func (plan Plan) abs(under string) string {
	return filepath.Join(plan.Dir, filepath.FromSlash(under))
}

// atTop is whether the plan's module is the one at the top.
func (plan Plan) atTop() bool {
	return plan.Rel == "" || plan.Rel == "."
}

// moduleDir is the absolute directory of the plan's module, where go is
// asked to build and to run the package whole.
func (plan Plan) moduleDir() string {
	if plan.atTop() {
		return plan.Dir
	}
	return plan.abs(plan.Rel)
}

// blocksOf is a test's profile read as blocks, each file named from the
// repository root as the key names it: under Rel for a nested module,
// whose profile names files under its own module path.
func (plan Plan) blocksOf(profile string) ([]block, error) {
	found, err := blocks(profile, plan.Module)
	if plan.atTop() {
		return found, err
	}
	for at := range found {
		found[at].file = path.Join(plan.Rel, found[at].file)
	}
	return found, err
}

// with runs a program by run with variables set, by env when there are
// any.
func (plan Plan) with(run Runner, dir string, env []string,
	program string, args ...string) (string, error) {
	if count.None(len(env)) {
		return run.Run(dir, program, args...)
	}
	words := append(append(append([]string{}, env...), program), args...)
	return run.Run(dir, "env", words...)
}

// packageDir is a package's folder under the module, "." for the
// module's own.
func packageDir(module, pkg string) string {
	if pkg == module {
		return "."
	}
	return strings.TrimPrefix(pkg, module+"/")
}

// packageArg is a package's folder as go test takes it.
func packageArg(rel string) string {
	if rel == "." {
		return rel
	}
	return "./" + rel
}

// split is what -test.list said: the tests, and the rest of what it
// lists: benchmarks, fuzz targets and examples.
func split(listed string) (tests, left []string) {
	for _, line := range strings.Fields(listed) {
		switch {
		case isTest(line, "Test"):
			tests = append(tests, line)
		case isTest(line, "Benchmark") || isTest(line, "Fuzz") ||
			isTest(line, "Example"):
			left = append(left, line)
		}
	}
	return tests, left
}

// runs is one collection's runs of its tests.
type runs struct {
	plan                 Plan
	run                  Runner
	binary, dir, scratch string
	hashes               Hashes
	where                index
	mutex                sync.Mutex
	measured             []string
	// child is what a test is given so that the go it runs is the go the
	// package was built by.
	child []string
}

// all runs every test, the plan's workers at once, and gives each one's
// record and every function a profile measured.
func (runs *runs) all(names []string) ([]Test, []string) {
	tests := make([]Test, len(names))
	jobs := make(chan int)
	var group sync.WaitGroup
	for range max(runs.plan.Workers, count.One) {
		group.Go(func() {
			for at := range jobs {
				tests[at] = runs.one(at, names[at])
			}
		})
	}
	for at := range names {
		jobs <- at
	}
	close(jobs)
	group.Wait()
	return tests, runs.measured
}

// one runs one test alone, with its own cover folder and profile, and
// gives its record. a test that failed, or whose file or profile cannot
// be read, reaches everything.
func (runs *runs) one(at int, name string) Test {
	plan := runs.plan
	cover := path.Join(runs.scratch, strconv.Itoa(at))
	profile := plan.abs(cover + ".out")
	env := append([]string{"GOCOVERDIR=" + plan.abs(cover)}, plan.Env...)
	env = append(env, runs.child...)
	started := plan.Clock()
	err := plan.Root.Mkdir(cover, folderMode)
	if err == nil {
		_, err = plan.with(runs.run, runs.dir, env, runs.binary,
			"-test.run=^"+name+"$", "-test.count=1",
			"-test.timeout="+plan.Timeout.String(),
			"-test.gocoverdir="+plan.abs(cover),
			"-test.coverprofile="+profile)
	}
	took := plan.Clock().Sub(started).Seconds()
	test := Test{Name: name, File: runs.hashes.Tests[name],
		Seconds: took, Passed: err == nil}
	raw, read := plan.Root.ReadFile(cover + ".out")
	found, parsed := plan.blocksOf(string(raw))
	ran, measured, known := functionsOf(found, runs.where)
	test.Everything = err != nil || read != nil || parsed != nil ||
		!known || test.File == ""
	if !test.Everything {
		test.Reached = ran
	}
	runs.mutex.Lock()
	defer runs.mutex.Unlock()
	runs.measured = append(runs.measured, measured...)
	return test
}

// toolchain is the variables that give a test the go the build ran
// under. with no answer from go, a test is given nothing.
//
// a module can ask for a newer go than the one on PATH, and go then
// runs the newer one from the module cache, putting it first on PATH
// for what it starts. a test binary run on its own has no such PATH,
// and a go it starts is the older one.
//
// that older go fetches the newer into the test's empty HOME.
func (plan Plan) toolchain(run Runner) []string {
	root, err := plan.with(run, plan.moduleDir(), plan.Env, "go", "env",
		"GOROOT")
	root = strings.TrimSpace(root)
	if err != nil || root == "" {
		return nil
	}
	bin := filepath.Join(root, "bin")
	return []string{"GOROOT=" + root, "PATH=" + bin +
		string(filepath.ListSeparator) + os.Getenv("PATH")}
}
