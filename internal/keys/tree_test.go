package keys_test

// These tests are about where a linked package's files are: a package
// is read when its directory is inside the tree, whatever its module,
// and is not when it is outside. doc/game5-keys.md, input 5.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/keys"
)

// linked adds a package that a links, in a module, in a directory. it
// has one go file, and the file is in the tree at name when name is.
func (w *world) linked(
	path, dir string, mod *keys.Mod, name string,
) {
	w.pkgs = append(w.pkgs, keys.Package{
		ImportPath: path, Dir: dir, Module: mod,
		GoFiles: []string{"x.go"},
	})
	deps := &w.pkg("ex/a.test").Deps
	*deps = append(*deps, path)
	if name != "" {
		w.files[name] = text("package x\n")
	}
}

// vendored is a module go reports from vendor/: no directory of its own
// and a version, as go does.
var vendored = &keys.Mod{Path: "v.example/x", Version: "v1.0.0"}

// workspace is a module of a go.work, as go reports it: Main, no
// version, and a directory.
func workspace(dir string) *keys.Mod {
	return &keys.Mod{Path: "m2", Main: true, Dir: dir}
}

// inputsOf is the names of a's inputs of one kind.
func inputsOf(w *world, t *testing.T, kind keys.Kind) []string {
	t.Helper()
	var got []string
	for _, in := range w.keys(t)["ex/a"].Inputs {
		if in.Kind == kind {
			got = append(got, in.Name)
		}
	}
	return got
}

// a vendored package can be edited, and its key moves by the file.
func TestAntiAVendoredPackageMovesTheKey(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.linked("v.example/x", "/r/vendor/v.example/x", vendored,
		"vendor/v.example/x/x.go")
	before := w.keys(t)["ex/a"]
	w.files["vendor/v.example/x/x.go"] = text("patched\n")
	var got []string
	for _, in := range w.keys(t)["ex/a"].Moved(before) {
		got = append(got, in.String())
	}
	want := []string{"Source vendor/v.example/x/x.go"}
	if !slices.Equal(got, want) {
		t.Errorf("a patched vendored file moved %q, want %q", got, want)
	}
}

// the anti-test: the same module outside the tree, as in the module
// cache, is keyed by its version and its files are not read: they are
// not there to read, and the key still gives.
func TestAntiAModuleOutsideTheTreeIsNotRead(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.linked("v.example/x", "/cache/v.example/x@v1.0.0", vendored, "")
	// a file by the same name at the root and by the module's own path
	// would be read by a key that went by the module
	w.files["x.go"] = text("package x\n")
	w.files["v.example/x/x.go"] = text("package x\n")
	for _, name := range inputsOf(w, t, keys.Source) {
		if strings.Contains(name, "x.go") && name != "a/a.go" {
			t.Errorf("a file outside the tree is keyed: %s", name)
		}
	}
	if got := inputsOf(w, t, keys.Module); !slices.Contains(got,
		"v.example/x") {
		t.Errorf("module inputs %q lack the module", got)
	}
}

// a workspace module inside the tree is read by its path from the tree.
func TestAntiAWorkspaceModuleInsideTheTreeIsRead(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.linked("m2/q", "/r/m2/q", workspace("/r/m2"), "m2/q/x.go")
	// the file a key made from the module's own path would read
	w.files["q/x.go"] = text("package other\n")
	if got := inputsOf(w, t, keys.Source); !slices.Contains(got,
		"m2/q/x.go") || slices.Contains(got, "q/x.go") {
		t.Errorf("sources %q, want m2/q/x.go and not q/x.go", got)
	}
	if got := inputsOf(w, t, keys.Module); len(got) != 1 {
		t.Errorf("module inputs %q, a workspace module inside is a file", got)
	}
	before := w.keys(t)["ex/a"]
	w.files["m2/q/x.go"] = text("edited\n")
	if w.keys(t)["ex/a"].Sum == before.Sum {
		t.Error("an edit in a workspace module inside the tree moved nothing")
	}
}

// a workspace module outside the tree is not read, and the key says it
// is not: it has no version, so an edit there is not seen.
func TestAntiAWorkspaceModuleOutsideTheTreeIsNamedUnversioned(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.linked("m2/q", "/elsewhere/m2/q", workspace("/elsewhere/m2"), "")
	// the file the old key read, from the wrong module
	w.files["q/x.go"] = text("package other\n")
	if got := inputsOf(w, t, keys.Source); slices.Contains(got, "q/x.go") {
		t.Errorf("a file of another module was read: %q", got)
	}
	got := inputsOf(w, t, keys.Module)
	if !slices.Contains(got, "m2"+" (unversioned)") {
		t.Errorf("module inputs %q do not say m2 is unversioned", got)
	}
}

// only a module that nothing names is called unversioned, and only
// when its files are not seen.
func TestAntiOnlyAnUnnamedModuleOutsideTheTreeIsUnversioned(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		dir  string
		mod  *keys.Mod
		want string
	}{
		"a version": {"/cache/x", &keys.Mod{
			Path: "x", Version: "v1.0.0"}, "x"},
		"a replace to a version": {"/cache/y", &keys.Mod{
			Path: "x", Version: "v1.0.0",
			Replace: &keys.Mod{Path: "y", Version: "v2.0.0"}}, "x"},
		"a replace to a directory": {"/out/y", &keys.Mod{
			Path: "x", Version: "v1.0.0",
			Replace: &keys.Mod{Path: "../y"}}, "x (unversioned)"},
		"no version": {"/out/x", &keys.Mod{Path: "x"}, "x (unversioned)"},
		"a replace to a directory, inside": {"/r/y", &keys.Mod{
			Path: "x", Version: "v1.0.0",
			Replace: &keys.Mod{Path: "./y"}}, "x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld()
			w.linked("x/p", test.dir, test.mod, "y/x.go")
			if got := inputsOf(w, t, keys.Module); !slices.Contains(got,
				test.want) {
				t.Errorf("module inputs %q, want %q", got, test.want)
			}
		})
	}
}

// a package under test that is not in the tree cannot be keyed.
func TestForRefusesAPackageOutsideTheTree(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.pkg("ex/a").Dir = "/elsewhere/a"
	if _, err := w.try(t); err == nil || !strings.Contains(err.Error(),
		"outside the tree") {
		t.Errorf("keyed a package outside the tree: %v", err)
	}
}

// the anti-test: a directory that begins like the root's is not in it.
func TestAntiADirThatStartsLikeTheRootIsOutside(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.linked("m2/q", "/rx/m2/q", workspace("/rx/m2"), "")
	w.files["rx/m2/q/x.go"] = text("package x\n")
	if got := inputsOf(w, t, keys.Source); slices.Contains(got,
		"../rx/m2/q/x.go") || slices.Contains(got, "rx/m2/q/x.go") {
		t.Errorf("a sibling of the root was read: %q", got)
	}
}

// the root may be named through a symbolic link, or by a relative path:
// go gives the directory it resolves to, and the files are found.
func TestForFindsTheTreeByAnyNameForTheRoot(t *testing.T) {
	t.Parallel()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct{ dir, goes string }{
		"through a link": {link, real},
		"relative":       {".", here},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld()
			for i := range w.pkgs {
				w.pkgs[i].Dir = strings.Replace(w.pkgs[i].Dir, "/r",
					test.goes, 1)
			}
			list := NewMockLister(gomock.NewController(t))
			list.EXPECT().GoVersion(test.dir).Return(w.version, nil)
			list.EXPECT().Settings(test.dir).Return(w.settings, nil)
			list.EXPECT().List(test.dir).Return(w.pkgs, nil)
			got, err := keys.For(w.files, list, test.dir, w.ask)
			if err != nil || len(got) != 3 {
				t.Errorf("keyed %d packages: %v", len(got), err)
			}
		})
	}
}

// the anti-test: a directory beside the link's target is not the root.
func TestAntiADirBesideTheRootsTargetIsOutside(t *testing.T) {
	t.Parallel()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	w := newWorld()
	for i := range w.pkgs {
		w.pkgs[i].Dir = strings.Replace(w.pkgs[i].Dir, "/r", real+"x", 1)
	}
	list := NewMockLister(gomock.NewController(t))
	list.EXPECT().GoVersion(link).Return(w.version, nil)
	list.EXPECT().Settings(link).Return(w.settings, nil)
	list.EXPECT().List(link).Return(w.pkgs, nil)
	if _, err := keys.For(w.files, list, link, w.ask); err == nil {
		t.Error("keyed packages that are beside the tree")
	}
}

// a test that imports rapid, as the text pgregory.net/rapid is in the
// import, gives the package the count of checks. cmd/game's splitRapid
// reads the same text: these two MUST agree.
func TestAntiRapidIsTheTextInAnImport(t *testing.T) {
	t.Parallel()
	for imp, want := range map[string]bool{
		"pgregory.net/rapid":             true,
		"pgregory.net/rapid/v2":          true,
		"pgregory.net/rapid/engine":      true,
		"pgregory.net/rapidly":           true,
		"example.com/pgregory.net/rapid": true,
		// they look alike and do not contain it
		"pgregory.net/rapi":  false,
		"pgregory.net/Rapid": false,
		"example.com/rapid":  false,
		"pgregory.net":       false,
		"rapid":              false,
	} {
		for _, external := range []bool{false, true} {
			w := newWorld()
			a := w.pkg("ex/a")
			a.TestImports = []string{"testing"}
			if external {
				a.XTestImports = []string{imp}
			} else {
				a.TestImports = append(a.TestImports, imp)
			}
			got := len(inputsOf(w, t, keys.Rapid)) == 1
			if got != want {
				t.Errorf("import %q (external %v): a rapid input is %v,"+
					" want %v", imp, external, got, want)
			}
		}
	}
}

// places is a tree in a real directory, and ways to reach it: repo,
// the tree, and sub in it; repox, which begins like it; other, outside.
// l1 and l2 are links to the directory they are all in.
type places struct{ real, l1, l2 string }

func linkedPlaces(t *testing.T) places {
	t.Helper()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"repo/sub", "repox/sub", "other/sub"} {
		if err := os.MkdirAll(filepath.Join(real, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := places{
		real: real,
		l1:   filepath.Join(t.TempDir(), "l1"),
		l2:   filepath.Join(t.TempDir(), "l2"),
	}
	for _, link := range []string{got.l1, got.l2} {
		if err := os.Symlink(real, link); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
	}
	return got
}

// seen is whether the keyed package a, in the tree at root, reads the
// file of a package linked from dir, which go names by the module m2.
func seen(t *testing.T, real, root, dir string) bool {
	t.Helper()
	w := newWorld()
	for i := range w.pkgs {
		w.pkgs[i].Dir = strings.Replace(w.pkgs[i].Dir, "/r", real+"/repo", 1)
	}
	w.linked("m2/q", dir, workspace(dir), "sub/x.go")
	w.files["dangle/x.go"] = text("package x\n")
	list := NewMockLister(gomock.NewController(t))
	list.EXPECT().GoVersion(root).Return(w.version, nil)
	list.EXPECT().Settings(root).Return(w.settings, nil)
	list.EXPECT().List(root).Return(w.pkgs, nil)
	got, err := keys.For(w.files, list, root, w.ask)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range got {
		if key.Package != "ex/a" {
			continue
		}
		for _, in := range key.Inputs {
			if in.Kind == keys.Source && strings.HasSuffix(in.Name, "/x.go") &&
				in.Name != "a/x.go" {
				return true
			}
		}
	}
	return false
}

// a linked directory is inside the tree however the tree or the
// directory is named: through a link, or through different ones. beside
// is the anti-test of each: the same names, to a place that begins like
// the tree and is not in it.
func TestAntiALinkAnywhereInTheNamesIsStillTheTree(t *testing.T) {
	t.Parallel()
	p := linkedPlaces(t)
	for name, test := range map[string]struct {
		root, dir, beside string
	}{
		"the root through a link": {
			p.l1 + "/repo", p.real + "/repo/sub", p.real + "/repox/sub"},
		"the directory through a link": {
			p.real + "/repo", p.l1 + "/repo/sub", p.l1 + "/repox/sub"},
		"each through a different link": {
			p.l1 + "/repo", p.l2 + "/repo/sub", p.l2 + "/repox/sub"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if !seen(t, p.real, test.root, test.dir) {
				t.Errorf("%s: %s is not in %s", name, test.dir, test.root)
			}
			if seen(t, p.real, test.root, test.beside) {
				t.Errorf("%s: %s is in %s", name, test.beside, test.root)
			}
		})
	}
}

// a link that leads outside the tree is outside it, and the anti-test
// is the same link name to a place inside.
func TestAntiALinkToOutsideTheTreeIsOutside(t *testing.T) {
	t.Parallel()
	p := linkedPlaces(t)
	root := p.real + "/repo"
	if seen(t, p.real, root, p.l1+"/other/sub") {
		t.Error("a link to a directory outside the tree is inside it")
	}
	if !seen(t, p.real, root, p.l1+"/repo/sub") {
		t.Error("a link to a directory inside the tree is outside it")
	}
}

// a link that leads nowhere is taken as given: inside when its own
// name is under the tree, outside when it is not.
func TestAntiADanglingLinkIsTakenAsGiven(t *testing.T) {
	t.Parallel()
	p := linkedPlaces(t)
	dangle := filepath.Join(t.TempDir(), "dangle")
	if err := os.Symlink(filepath.Join(p.real, "nowhere"), dangle); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	root := p.real + "/repo"
	if seen(t, p.real, root, dangle) {
		t.Error("a dangling link outside the tree is inside it")
	}
	// the one under the tree, by its own name
	if err := os.Symlink(filepath.Join(p.real, "nowhere"),
		filepath.Join(root, "dangle")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	if !seen(t, p.real, root, root+"/dangle") {
		t.Error("a dangling link under the tree is outside it")
	}
}
