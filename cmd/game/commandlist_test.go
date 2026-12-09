package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// nestedFiles is a repository whose root has no cmd/, with a command in
// a nested module.
func nestedFiles() map[string]string {
	return map[string]string{
		"go.mod":                    "module example.org/slayer\n\ngo 1.27\n",
		"azazel/go.mod":             "module example.org/slayer/azazel\n\ngo 1.27\n",
		"azazel/cmd/azazel/main.go": "package main\n",
	}
}

// goBuilds is the go build calls a stand-in was given.
func goBuilds(stand *tools) []call {
	var builds []call
	for _, each := range stand.calls {
		if each.name == "go" && len(each.args) > 0 && each.args[0] == "build" {
			builds = append(builds, each)
		}
	}
	return builds
}

// A command of a nested module is built in that module's directory, with
// the absolute path under the root's bin/ for -o; a command of the root
// keeps the relative one.
func TestBuildGivesANestedCommandItsModuleAndAnAbsoluteOutput(t *testing.T) {
	t.Parallel()
	files := nestedFiles()
	files["cmd/slay/main.go"] = "package main\n"
	work := freshTree(t, "x", files)
	stand := &tools{}
	if err := buildBinaries(work, blankConfig(), "", stand.run,
		&bytes.Buffer{}, false); err != nil {
		t.Fatal(err)
	}
	builds := goBuilds(stand)
	if len(builds) != 2 {
		t.Fatalf("built %d, want 2: %v", len(builds), builds)
	}
	nested := builds[1]
	if nested.dir != filepath.Join(work.Dir(), "azazel") ||
		!slices.Contains(nested.args, filepath.Join(work.Dir(), "bin", "azazel")) ||
		nested.args[len(nested.args)-1] != "./cmd/azazel" {
		t.Errorf("nested build: %v", nested)
	}
	root := builds[0]
	if root.dir != work.Dir() || !slices.Contains(root.args, "bin/slay") {
		t.Errorf("the root's own build changed: %v", root)
	}
	if signed := slices.IndexFunc(stand.calls, func(each call) bool {
		return each.name == "codesign"
	}); signed >= 0 && stand.calls[signed].dir != work.Dir() {
		t.Errorf("signed from %s, want the root", stand.calls[signed].dir)
	}
}

// A cmd/<name> holding its own go.mod is a module built at "." from its
// directory, and not also built as a package of the module above it.
func TestBuildGivesACommandThatIsAModuleItsOwnDirectory(t *testing.T) {
	t.Parallel()
	work := freshTree(t, "x", map[string]string{
		"go.mod":              "module example.org/slayer\n\ngo 1.27\n",
		"cmd/grissom/go.mod":  "module example.org/grissom\n\ngo 1.27\n",
		"cmd/grissom/main.go": "package main\n",
		"cmd/slay/main.go":    "package main\n",
	})
	stand := &tools{}
	if err := buildBinaries(work, blankConfig(), "", stand.run,
		&bytes.Buffer{}, false); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, each := range goBuilds(stand) {
		if slices.Contains(each.args, "./cmd/grissom") {
			t.Errorf("grissom built as a package of the root: %v", each)
		}
		if each.dir == filepath.Join(work.Dir(), "cmd", "grissom") {
			found = true
			want := filepath.Join(work.Dir(), "bin", "grissom")
			if !slices.Contains(each.args, want) ||
				each.args[len(each.args)-1] != "." {
				t.Errorf("grissom build: %v", each)
			}
		}
	}
	if !found {
		t.Errorf("grissom not built in its own directory: %v", stand.calls)
	}
}

// Two modules giving one command name is refused, naming both, before
// anything is built.
func TestTwoModulesGivingOneCommandAreRefused(t *testing.T) {
	t.Parallel()
	files := nestedFiles()
	files["other/go.mod"] = "module example.org/slayer/other\n\ngo 1.27\n"
	files["other/cmd/azazel/main.go"] = "package main\n"
	work := freshTree(t, "x", files)
	stand := &tools{}
	err := buildBinaries(work, blankConfig(), "", stand.run,
		&bytes.Buffer{}, false)
	if !errors.Is(err, errCommandClash) || !strings.Contains(err.Error(), "azazel") ||
		!strings.Contains(err.Error(), "other") {
		t.Errorf("a clash gave %v", err)
	}
	if len(stand.calls) != 0 {
		t.Errorf("a refused build ran %v", stand.calls)
	}
	delete(files, "other/cmd/azazel/main.go")
	files["other/cmd/other/main.go"] = "package main\n"
	if _, err := commandsOf(tree(t, files)); err != nil {
		t.Errorf("different names clashed: %v", err)
	}
}

// A root with no cmd/ but a command in a nested module has binaries to
// build, which is what the release and verify gates ask; a root with a
// module and no command has none.
func TestAGateSeesACommandOfANestedModule(t *testing.T) {
	t.Parallel()
	if has, err := hasCommands(tree(t, nestedFiles())); !has || err != nil {
		t.Errorf("a nested module's command was not seen: %v", err)
	}
	library := nestedFiles()
	delete(library, "azazel/cmd/azazel/main.go")
	if has, err := hasCommands(tree(t, library)); has || err != nil {
		t.Errorf("a repository with no command has binaries: %v", err)
	}
	root := map[string]string{"cmd/a/main.go": "package main\n"}
	if has, err := hasCommands(tree(t, root)); !has || err != nil {
		t.Errorf("a root cmd/ was not seen: %v", err)
	}
}

// brokenModule is the module directory whose go.mod go cannot read.
const brokenModule = "broken"

// unreadableFiles is a tree of no root cmd/, a nested module with a
// command, and a nested module whose go.mod is not one; with a root
// go.mod when rooted.
func unreadableFiles(rooted bool) map[string]string {
	files := nestedFiles()
	files[brokenModule+"/go.mod"] = "this is not a go.mod\n"
	if !rooted {
		delete(files, "go.mod")
	}
	return files
}

// a tree whose modules cannot be read cannot say it has no command: the
// gate is told why, not that there is nothing to build.
func TestAGateIsToldOfAModuleItCannotRead(t *testing.T) {
	t.Parallel()
	has, err := hasCommands(tree(t, unreadableFiles(true)))
	if has || !errors.Is(err, errCommandsUnknown) ||
		!strings.Contains(err.Error(), brokenModule) {
		t.Errorf("an unreadable module gave %t, %v", has, err)
	}
}

// the anti-test: two modules giving one name still have binaries, so the
// build is the one to say the clash.
func TestAntiAGateStillSeesAClashAsCommands(t *testing.T) {
	t.Parallel()
	files := nestedFiles()
	files["other/go.mod"] = "module example.org/slayer/other\n\ngo 1.27\n"
	files["other/cmd/azazel/main.go"] = "package main\n"
	if has, err := hasCommands(tree(t, files)); !has || err != nil {
		t.Errorf("a clash gave %t, %v", has, err)
	}
}

// verify of a tree whose modules cannot be read is Go by check's rule:
// its check runs and refuses, and the build is never passed over as if
// there were nothing to build.
func TestVerifyRefusesTheBuildOfATreeItCannotRead(t *testing.T) {
	freshHome(t)
	work := tree(t, unreadableFiles(false))
	var out bytes.Buffer
	err := verifyWith(repoAt(work), blankConfig(), nil, &out)
	said := out.String()
	if err == nil || !strings.Contains(said,
		`"step":"check","state":"fail"`) ||
		strings.Contains(said, `"step":"build","state":"ok"`) {
		t.Errorf("verify of an unreadable module: %v\n%s", err, said)
	}
}

// a release's harden build refuses, naming the module it cannot read,
// rather than auditing a tree it built nothing of.
func TestHardenBuildRefusesATreeItCannotRead(t *testing.T) {
	t.Parallel()
	work := repoAt(tree(t, unreadableFiles(true)))
	_, err := hardenBuilt(work, blankConfig(), notRun(t), &bytes.Buffer{})
	if !errors.Is(err, errCommandsUnknown) ||
		!strings.Contains(err.Error(), brokenModule) {
		t.Errorf("harden of an unreadable module: %v", err)
	}
}

// install finds bin/<name> of a nested command and takes the repository
// for another module's; with the binary unbuilt it says which.
func TestInstallFindsANestedCommand(t *testing.T) {
	t.Parallel()
	root := tree(t, nestedFiles())
	here := repoAt(root)
	if !isOtherModule(here) {
		t.Error("a root of nested commands was taken for game's own")
	}
	dir := filepath.Join(t.TempDir(), "bin")
	err := installCommands(here, dir, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "bin/azazel") {
		t.Fatalf("unbuilt gave %v, want bin/azazel named", err)
	}
	write(t, filepath.Join(root, "bin", "azazel"), "built")
	if err := installCommands(here, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "azazel")); err != nil ||
		string(data) != "built" {
		t.Errorf("installed %q, %v", data, err)
	}
}

// aslr go and leaks go build and visit the nested binary too.
func TestAslrAndLeaksVisitANestedBinary(t *testing.T) {
	t.Parallel()
	root := tree(t, nestedFiles())
	want := filepath.Join(root, "bin", "azazel")
	for name, visit := range map[string]func(*tools) error{
		"aslr": func(stand *tools) error {
			return aslrGo(root, nil, stand.run, &bytes.Buffer{})
		},
		"leaks": func(stand *tools) error {
			return leaksGo(root, nil, stand.run, &bytes.Buffer{})
		},
	} {
		stand := &tools{}
		_ = visit(stand)
		builds := goBuilds(stand)
		if len(builds) != 1 || builds[0].dir != filepath.Join(root, "azazel") ||
			!slices.Contains(builds[0].args, want) {
			t.Errorf("%s built %v", name, builds)
		}
		if name == "leaks" && !slices.ContainsFunc(stand.calls, func(each call) bool {
			return each.name == leaksTool && each.dir == root &&
				slices.Contains(each.args, "bin/azazel")
		}) {
			t.Errorf("leaks did not run bin/azazel from the root: %v", stand.calls)
		}
	}
}
