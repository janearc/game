package contain_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
)

// kept is every name a world's environment holds, and no other.
var kept = []string{
	"HOME", "TMPDIR", "GOCACHE", "GOMODCACHE", "GOPATH", "GOFLAGS", "GOWORK",
	"GOTOOLCHAIN", "GIT_CONFIG_NOSYSTEM", "PATH", "GOPROXY", "GOSUMDB",
	"GOPRIVATE", "GONOSUMDB", "GONOPROXY", "GOINSECURE",
}

// where is a module cache, a go path and fetch settings that stand for
// the caller's.
var where = located()

// located asks go in an environment that sets the two paths, every fetch
// setting but GOINSECURE, and the toolchain, with no `go env -w` file to
// read.
func located() *contain.Go {
	caller := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"),
		"GOENV=off", "GOMODCACHE=/modules/pkg/mod", "GOPATH=/modules",
		"GOPROXY=file:///modules/proxy", "GOSUMDB=off",
		"GOPRIVATE=example.invalid/*", "GONOSUMDB=example.invalid/*",
		"GONOPROXY=example.invalid/*", "GOINSECURE=", "GOTOOLCHAIN=local"}
	found, err := contain.Locate(caller)
	if err != nil {
		panic(err)
	}
	return found
}

// the modes the tests give files and folders, defined here.
const (
	fileMode   = 0o644 // defined here: the owner writes, everyone reads
	closedMode = 0o500 // defined here: the owner reads, no one writes
	openMode   = 0o755 // defined here: the owner writes, everyone reads
	mostNames  = 12    // defined here: most variables a caller is drawn
)

// worldFor is a world made in a folder of the test's own, removed with
// the test.
func worldFor(t *testing.T, caller []string) *contain.World {
	t.Helper()
	world, err := contain.Make(contain.Disk(), t.TempDir(), caller, where)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(removing{world: world}.remove)
	return world
}

// removing is a world to remove when the test is over.
type removing struct{ world *contain.World }

// remove takes the world away.
func (done removing) remove() { done.world.Remove() }

// opening is a folder to open again when the test is over.
type opening struct{ path string }

// open gives the folder its mode back so the test's own folder can go.
func (done opening) open() { os.Chmod(done.path, openMode) }

// valueOf is a variable's value in an environment, and whether it is
// there at all.
func valueOf(env []string, name string) (string, bool) {
	for _, each := range env {
		if value, found := strings.CutPrefix(each, name+"="); found {
			return value, true
		}
	}
	return "", false
}

// leaks is what in env is the caller's and not the world's to give: a
// name that is not kept, a name twice, or a value the caller set for any
// name but PATH.
func leaks(env, caller []string) []string {
	var found []string
	seen := map[string]bool{}
	for _, each := range env {
		name, value, _ := strings.Cut(each, "=")
		if !slices.Contains(kept, name) || seen[name] {
			found = append(found, each)
		}
		seen[name] = true
		for _, theirs := range caller {
			_, mine, _ := strings.Cut(theirs, "=")
			if name != "PATH" && value != "" && value == mine {
				found = append(found, each)
			}
		}
	}
	return found
}

// the world is the variables the docs name, with the run's own folders,
// the caller's module paths and nothing else.
func TestTheEnvironmentIsWhatTheDocsName(t *testing.T) {
	t.Parallel()
	world := worldFor(t, []string{"PATH=/usr/bin:/bin", "HOME=/users/me"})
	env := world.Env("/scratch")
	want := map[string]string{
		"HOME":                world.Home(),
		"TMPDIR":              "/scratch",
		"GOCACHE":             world.Cache(),
		"GOMODCACHE":          "/modules/pkg/mod",
		"GOPATH":              "/modules",
		"GOFLAGS":             "",
		"GOWORK":              "off",
		"GOTOOLCHAIN":         "local",
		"GIT_CONFIG_NOSYSTEM": "1",
		"PATH":                "/usr/bin:/bin",
		"GOPROXY":             "file:///modules/proxy",
		"GOSUMDB":             "off",
		"GOPRIVATE":           "example.invalid/*",
		"GONOSUMDB":           "example.invalid/*",
		"GONOPROXY":           "example.invalid/*",
	}
	if len(env) != len(want) {
		t.Errorf("the environment holds %d variables, want %d: %v",
			len(env), len(want), env)
	}
	for name, value := range want {
		if got, found := valueOf(env, name); !found || got != value {
			t.Errorf("%s is %q (set: %v), want %q", name, got, found, value)
		}
	}
}

// a caller with no PATH gives the world none, and one with two gives the
// last, as a process is given.
func TestPathIsTheCallersLastOrNone(t *testing.T) {
	t.Parallel()
	none := worldFor(t, []string{"HOME=/users/me"}).Env("/scratch")
	if _, found := valueOf(none, "PATH"); found {
		t.Errorf("a PATH from nowhere: %v", none)
	}
	twice := []string{"PATH=/first", "PATH=/second"}
	got, _ := valueOf(worldFor(t, twice).Env("/scratch"), "PATH")
	if got != "/second" {
		t.Errorf("PATH is %q, want the last", got)
	}
}

// the home holds a .gitconfig that names no person, and the folders are
// inside the world's own.
func TestTheHomeHoldsTheIdentityOfNoPerson(t *testing.T) {
	t.Parallel()
	world := worldFor(t, nil)
	config := filepath.Join(world.Home(), ".gitconfig")
	body, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name = game mutants",
		"email = mutants@example.invalid", "defaultBranch = main"} {
		if !strings.Contains(string(body), want) {
			t.Errorf(".gitconfig lacks %q:\n%s", want, body)
		}
	}
	for _, folder := range []string{world.Home(), world.Tmp(), world.Cache()} {
		inside, err := filepath.Rel(world.Dir(), folder)
		if err != nil || strings.HasPrefix(inside, "..") {
			t.Errorf("%s is not inside %s", folder, world.Dir())
		}
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			t.Errorf("%s was not made: %v", folder, err)
		}
	}
}

// the world is made inside the place given, which is made if it is not
// there, and Remove takes all of it.
func TestAWorldIsMadeInThePlaceAndRemoved(t *testing.T) {
	t.Parallel()
	place := filepath.Join(t.TempDir(), "not", "yet", "there")
	world, err := contain.Make(contain.Disk(), place, nil, where)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(world.Dir())
	if filepath.Dir(world.Dir()) != place ||
		!strings.HasPrefix(name, "game-mutants-") {
		t.Errorf("the world is at %s, not a folder of its own in %s",
			world.Dir(), place)
	}
	if err := world.Remove(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(place); len(left) != count.Nothing {
		t.Errorf("Remove left %v", left)
	}
}

// a place that cannot be made, or made into, is the error of Make and
// leaves nothing behind.
func TestAPlaceThatCannotBeUsedIsAnError(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	under := filepath.Join(file, "under")
	_, err := contain.Make(contain.Disk(), under, nil, where)
	if err == nil || !strings.HasPrefix(err.Error(),
		"making the place for runs: ") {
		t.Errorf("a place under a file: %v", err)
	}
	closed := filepath.Join(t.TempDir(), "closed")
	if err := os.Mkdir(closed, closedMode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(opening{path: closed}.open)
	_, err = contain.Make(contain.Disk(), closed, nil, where)
	if err == nil {
		t.Skip("a folder that is closed to its owner was made into; " +
			"this user is not held by modes")
	}
	if !strings.HasPrefix(err.Error(), "making the run's own folder: ") {
		t.Errorf("a place closed to its owner: %v", err)
	}
}

// the place a world is made in, and the world's folders, are their
// owner's to write and anyone's to read, and so is its .gitconfig.
func TestAWorldIsLaidWithItsModes(t *testing.T) {
	t.Parallel()
	place := filepath.Join(t.TempDir(), "runs")
	world, err := contain.Make(contain.Disk(), place, nil, where)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(removing{world: world}.remove)
	folders := []string{place, world.Home(), world.Tmp(), world.Cache()}
	for _, folder := range folders {
		modeIs(t, folder, openMode)
	}
	config := filepath.Join(world.Home(), ".gitconfig")
	modeIs(t, config, fileMode)
}

// modeIs fails the test if the path's mode is not the one given.
func modeIs(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != mode {
		t.Errorf("%s is %v, want %v", path, got, mode)
	}
}

// nothing of the caller's is in the environment, whatever the caller
// sets, but its PATH. the caller's variables are drawn: names the world
// keeps and names it does not, with values that are the caller's own.
func TestNoVariableOfTheCallersReachesTheWorld(t *testing.T) {
	t.Parallel()
	known := []string{"SSH_AUTH_SOCK", "GIT_AUTHOR_NAME", "GIT_DIR",
		"AWS_SECRET_ACCESS_KEY", "SHELL"}
	named := rapid.SampledFrom(append(known, kept...))
	other := rapid.StringMatching(`[A-Z][A-Z0-9_]{0,12}`)
	prop := callersProperty{place: t.TempDir(), names: rapid.OneOf(named, other)}
	rapid.Check(t, prop.check)
}

// callersProperty is the property that nothing of a drawn caller's
// environment reaches the world but its PATH.
type callersProperty struct {
	place string
	names *rapid.Generator[string]
}

// caller draws an environment, one variable at a time.
func (prop callersProperty) caller(t *rapid.T) []string {
	var caller []string
	many := rapid.IntRange(count.Nothing, mostNames).Draw(t, "variables")
	values := rapid.StringMatching(`caller-[a-z0-9/]{1,12}`)
	for range many {
		name := prop.names.Draw(t, "name")
		caller = append(caller, name+"="+values.Draw(t, "value"))
	}
	return caller
}

// check is the property as rapid runs it.
func (prop callersProperty) check(t *rapid.T) {
	caller := prop.caller(t)
	world, err := contain.Make(contain.Disk(), prop.place, caller, where)
	if err != nil {
		t.Fatal(err)
	}
	defer world.Remove()
	env := world.Env(world.Tmp())
	if found := leaks(env, caller); len(found) != count.Nothing {
		t.Fatalf("the caller's environment reached the world: %v\nfrom %v",
			found, caller)
	}
	var theirs []string
	for _, each := range caller {
		if value, found := strings.CutPrefix(each, "PATH="); found {
			theirs = append(theirs, value)
		}
	}
	got, found := valueOf(env, "PATH")
	if found != count.Positive(len(theirs)) ||
		(found && got != theirs[len(theirs)-count.One]) {
		t.Fatalf("PATH is %q (set: %v) from %v", got, found, theirs)
	}
}

// the check above sees a leak: the same check, given an environment made
// of the caller's, finds names the world does not keep and the caller's
// values.
func TestAntiTheLeakCheckSeesTheCallersEnvironment(t *testing.T) {
	t.Parallel()
	caller := []string{"SSH_AUTH_SOCK=caller-agent", "HOME=caller-home",
		"PATH=/usr/bin"}
	world := worldFor(t, caller)
	if found := leaks(world.Env("/scratch"), caller); len(found) != count.Nothing {
		t.Fatalf("the world leaks: %v", found)
	}
	leaky := append(world.Env("/scratch"), caller...)
	if found := leaks(leaky, caller); len(found) < len(caller) {
		t.Errorf("the check found %v in an environment of the caller's", found)
	}
}
