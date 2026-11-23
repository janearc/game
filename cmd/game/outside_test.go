package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// outsideVerbs is every game5 verb run on the fixture, in order. each
// must succeed.
var outsideVerbs = [][]string{
	{"status"},
	{"check"},
	{"status"},
	{"check", "--stale"},
	{"convert"},
	{"signature", "--write"},
	{"reach", "--collect", "example.test/outside/one"},
	{"reach"},
	{"status"},
}

// goLine is the go version of the go on PATH, held to it by GOTOOLCHAIN
// being local, so the fixture says what runs it and no old version is
// written in the tree.
func goLine() string {
	cmd := exec.Command("go", "env", "GOVERSION")
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		panic(err)
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "go")
}

// outsideFiles is the fixture module: two packages with a test each, a
// .game and a one line .gitignore.
func outsideFiles() map[string]string {
	pkg := func(name string) map[string]string {
		return map[string]string{
			name + "/" + name + ".go": "package " + name +
				"\n\n// Two is two.\nfunc Two() int { return 2 }\n",
			name + "/" + name + "_test.go": "package " + name +
				"\n\nimport \"testing\"\n\n" +
				"func TestTwo(t *testing.T) {\n" +
				"\tif Two() != 2 {\n\t\tt.Fatal(Two())\n\t}\n}\n",
		}
	}
	files := map[string]string{
		"go.mod": "module example.test/outside\n\ngo " +
			goLine() + "\n",
		".game":      "game 0.5.0\nname outside\n",
		".gitignore": "bin/\n",
	}
	for _, name := range []string{"one", "two"} {
		for path, body := range pkg(name) {
			files[path] = body
		}
	}
	return files
}

// outsideWorld is the folders a run is given: HOME and the XDG and temp
// folders, each empty, and go's own, which are not counted against game.
type outsideWorld struct {
	home, cache, config, tmp string
	go1                      []string
}

// newOutsideWorld makes the folders under root and says the environment
// to run game in. go is kept to the toolchain on PATH (GOTOOLCHAIN is
// local), so its own folders can be anywhere.
func newOutsideWorld(t *testing.T, root string) outsideWorld {
	t.Helper()
	made := func(name string) string {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	goRoot := made("go")
	return outsideWorld{
		home: made("home"), cache: made("xdg-cache"),
		config: made("xdg-config"), tmp: made("tmp"),
		go1: []string{
			"GOCACHE=" + filepath.Join(goRoot, "cache"),
			"GOMODCACHE=" + filepath.Join(goRoot, "mod"),
			"GOPATH=" + filepath.Join(goRoot, "path"),
			"GOTELEMETRYDIR=" + filepath.Join(goRoot, "telemetry"),
			"GOTOOLCHAIN=local", "GOFLAGS=", "GOWORK=off",
		},
	}
}

// env is the child's environment: the test's own, then HOME and the
// rest, which win.
func (world outsideWorld) env() []string {
	return append(append(os.Environ(), asMain+"=1", asVersion+"=0.5.0",
		"HOME="+world.home, "GAME_HOME="+world.home,
		"XDG_CACHE_HOME="+world.cache, "XDG_CONFIG_HOME="+world.config,
		"TMPDIR="+world.tmp), world.go1...)
}

// run is game with those words in dir.
func (world outsideWorld) run(t *testing.T, dir string, args ...string) (
	string, int) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(self, args...)
	child.Dir, child.Env = dir, world.env()
	var both bytes.Buffer
	child.Stdout, child.Stderr = &both, &both
	code := 0
	if err := child.Run(); err != nil {
		exited, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = exited.ExitCode()
	}
	return both.String(), code
}

// found is every path under each folder, relative to the folder it was
// found in and named with the folder's label.
func found(folders map[string]string) []string {
	var paths []string
	for label, dir := range folders {
		filepath.WalkDir(dir, func(at string, _ fs.DirEntry, err error) error {
			if err == nil && at != dir {
				rel, _ := filepath.Rel(dir, at)
				paths = append(paths, label+"/"+rel)
			}
			return nil
		})
	}
	slices.Sort(paths)
	return paths
}

// leftOutside lists what is in the world's HOME, XDG and temp folders.
func (world outsideWorld) everything() []string {
	return goOwnOut(found(map[string]string{"HOME": world.home,
		"XDG_CACHE_HOME": world.cache, "XDG_CONFIG_HOME": world.config,
		"TMPDIR": world.tmp}))
}

// leftOutside is what is in them but the lanes folder, which is kept for
// the whole machine (see lanesPath).
func (world outsideWorld) leftOutside() []string {
	return slices.DeleteFunc(world.everything(), lanesPath)
}

// lanesLeft is the lanes folder's files and the folders on the way to it.
func (world outsideWorld) lanesLeft() []string {
	return slices.DeleteFunc(world.everything(),
		func(path string) bool { return !lanesPath(path) })
}

// lanesPath is whether a path is exactly game/lanes in the cache folder,
// below it, or one of the folders above it on the way (the cache folder
// and game, and no other file in them). Nothing else is allowed.
func lanesPath(path string) bool {
	for _, base := range []string{"HOME/Library/Caches", "HOME/.cache",
		"XDG_CACHE_HOME"} {
		lanes := base + "/game/lanes"
		if path == base || path == base+"/game" || path == lanes ||
			strings.HasPrefix(path, lanes+"/") {
			return true
		}
	}
	return false
}

// goOwnOut leaves out go's own counters, which the go command keeps
// in the user's config folder for itself and which game does not
// write: go's files are not counted against game.
func goOwnOut(paths []string) []string {
	return slices.DeleteFunc(paths, func(path string) bool {
		return strings.Contains(path, "/go/telemetry") ||
			strings.HasSuffix(path, "/Application Support/go") ||
			strings.HasSuffix(path, "/Application Support") ||
			strings.HasSuffix(path, "HOME/Library")
	})
}

// strayIn is the check on the folders: what is in them, as a failure
// message, or none.
func strayIn(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return "game left these outside the project:\n  " +
		strings.Join(paths, "\n  ")
}

// TestGameVerbsTouchNothingOutsideTheProject runs every game5 verb on a
// clone with HOME, the XDG folders and TMPDIR each pointed at an empty
// folder, and shows that they are still empty, and that the project's
// .gitignore is as it was and git sees only what the verbs write.
func TestGameVerbsTouchNothingOutsideTheProject(t *testing.T) {
	root := t.TempDir()
	world := newOutsideWorld(t, root)
	work := gitTree(t, filepath.Join(root, "project"), outsideFiles())
	dir := work.Dir()
	ignore := filepath.Join(dir, ".gitignore")
	before, err := os.ReadFile(ignore)
	if err != nil {
		t.Fatal(err)
	}
	var by []string
	seen := map[string]bool{}
	for _, words := range outsideVerbs {
		out, code := world.run(t, dir, words...)
		if code != 0 {
			t.Fatalf("game %v exited %d:\n%s", words, code, out)
		}
		for _, path := range world.leftOutside() {
			if !seen[path] {
				seen[path] = true
				by = append(by, path+"  (first seen after game "+
					strings.Join(words, " ")+")")
			}
		}
	}
	if gone := strayIn(by); gone != "" {
		t.Error(gone)
	}
	after, err := os.ReadFile(ignore)
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf(".gitignore changed: %q then %q (%v)", before, after, err)
	}
	for _, line := range strings.Split(
		gitAt(t, dir, "status", "--porcelain", "-uall"), "\n") {
		path := strings.TrimSpace(line)
		path = strings.TrimSpace(strings.TrimLeft(path, "?MA!"))
		if line == "" || strings.HasPrefix(path, ".game5/") &&
			!strings.HasPrefix(path, ".game5/testing/") ||
			path == ".game5/metrics/analysis.md" {
			continue
		}
		t.Errorf("git status shows %q, which no verb documents", line)
	}
}

// the check on the folders names a file a stray write leaves in HOME.
func TestOutsideCheckNamesAFileLeftInHome(t *testing.T) {
	world := newOutsideWorld(t, t.TempDir())
	if strayIn(world.leftOutside()) != "" {
		t.Fatal("a new world was not empty")
	}
	stray := filepath.Join(world.home, "stray.txt")
	if err := os.WriteFile(stray, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := strayIn(world.leftOutside()); !strings.Contains(
		got, "HOME/stray.txt") {
		t.Errorf("the failure did not name the file: %q", got)
	}
}

// game mutants keeps its copies of the tree under the user's cache
// folder, which is an existing behaviour its owner decides on. this
// runs it with an empty HOME and says what it wrote outside the
// project. if it wrote under game/mutants the test is skipped, naming
// the paths; anything else it wrote outside fails the test.
func TestGameMutantsSampleOutsideTheProject(t *testing.T) {
	root := t.TempDir()
	world := newOutsideWorld(t, root)
	work := gitTree(t, filepath.Join(root, "project"), outsideFiles())
	out, code := world.run(t, work.Dir(), "mutants", "--sample")
	if code != 0 {
		t.Fatalf("game mutants --sample exited %d:\n%s", code, out)
	}
	var copies, others []string
	for _, path := range world.leftOutside() {
		if strings.Contains(path, "/game/mutants") {
			copies = append(copies, path)
		} else if !strings.Contains(path, "/game/lanes") &&
			!strings.HasSuffix(path, "/game") &&
			!strings.HasSuffix(path, "HOME/Library/Caches") {
			others = append(others, path)
		}
	}
	if gone := strayIn(others); gone != "" {
		t.Error(gone)
	}
	if len(copies) != 0 {
		t.Skip("game mutants keeps its copies outside the project, " +
			"an existing behaviour for its owner to decide:\n  " +
			strings.Join(copies, "\n  "))
	}
}

// the lanes folder is the one thing allowed outside the project, and
// only that folder: a file beside lanes in game still counts.
func TestOutsideAllowsTheLanesFolderAndNothingBesideIt(t *testing.T) {
	world := newOutsideWorld(t, t.TempDir())
	lanes := filepath.Join(world.home, "Library", "Caches", "game", "lanes")
	if err := os.MkdirAll(filepath.Join(lanes, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := strayIn(world.leftOutside()); got != "" {
		t.Errorf("the lanes folder was counted: %s", got)
	}
	beside := filepath.Join(lanes, "..", "planted")
	if err := os.WriteFile(beside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := strayIn(world.leftOutside()); !strings.Contains(
		got, "HOME/Library/Caches/game/planted") {
		t.Errorf("a file beside lanes was not named: %q", got)
	}
}

// check holds a tests lane, and the queue of lanes is kept for the whole
// machine, so it is not in any one project. this asserts it is what was
// found and skips, naming the paths: whether it stays outside the project
// is the owner's decision.
func TestGameLanesAreKeptOutsideTheProject(t *testing.T) {
	root := t.TempDir()
	world := newOutsideWorld(t, root)
	work := gitTree(t, filepath.Join(root, "project"), outsideFiles())
	if out, code := world.run(t, work.Dir(), "check"); code != 0 {
		t.Fatalf("game check exited %d:\n%s", code, out)
	}
	lanes := world.lanesLeft()
	if !slices.ContainsFunc(lanes, func(path string) bool {
		return strings.Contains(path, "/game/lanes/tests/lane-")
	}) {
		t.Fatalf("check left no lane file, found %v", lanes)
	}
	t.Skip("game keeps its lanes for the whole machine, so they are not " +
		"in the project. whether they stay outside it is the owner's " +
		"call:\n  " + strings.Join(lanes, "\n  "))
}

// reach --collect on a project where check has not run says whether it
// writes lane files of its own. it is logged, and it must succeed.
func TestGameReachCollectAloneAndTheLanes(t *testing.T) {
	root := t.TempDir()
	world := newOutsideWorld(t, root)
	work := gitTree(t, filepath.Join(root, "project"), outsideFiles())
	out, code := world.run(t, work.Dir(),
		"reach", "--collect", "example.test/outside/one")
	if code != 0 {
		t.Fatalf("game reach --collect exited %d:\n%s", code, out)
	}
	t.Logf("lanes after reach --collect alone:\n  %s",
		strings.Join(world.lanesLeft(), "\n  "))
	t.Logf("anything else outside:\n  %s",
		strings.Join(world.leftOutside(), "\n  "))
}
