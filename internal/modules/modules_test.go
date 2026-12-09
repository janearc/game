package modules_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/modules"
)

// lay writes files, named from the root of a new directory, and is that
// directory.
func lay(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// modFor is a go.mod for a module path.
func modFor(path string) string {
	return "module " + path + "\n\ngo 1.27\n"
}

// relsOf is the Rel of each module, in order.
func relsOf(found []modules.Module) []string {
	var rels []string
	for _, module := range found {
		rels = append(rels, module.Rel)
	}
	return rels
}

// skippedKinds is a go.mod in each kind of directory the search passes
// over, so each that is found is a failure.
var skippedKinds = map[string]string{
	".git/go.mod":                modFor("example.com/git"),
	"testdata/go.mod":            modFor("example.com/testdata"),
	"vendor/go.mod":              modFor("example.com/vendor"),
	"node_modules/go.mod":        modFor("example.com/node"),
	".hidden/go.mod":             modFor("example.com/hidden"),
	"_under/go.mod":              modFor("example.com/under"),
	"bin/go.mod":                 modFor("example.com/bin"),
	"azazel/testdata/x/go.mod":   modFor("example.com/deep"),
	"azazel/vendor/y/go.mod":     modFor("example.com/deepvendor"),
	"ferruccio/native/go.mod":    modFor("example.com/root/ferruccio/native"),
	"ferruccio/go.mod":           modFor("example.com/root/ferruccio"),
	"azazel/go.mod":              modFor("example.com/root/azazel"),
	"go.mod":                     modFor("example.com/root"),
	"azazel/bin/keep/go.mod":     modFor("example.com/root/azazel/bin/keep"),
	"zzz/_hidden/ignored/go.mod": modFor("example.com/zzz"),
}

// Find lists the root and the nested modules, passes over every skipped
// kind of directory, and sorts with the root first.
func TestFindListsModulesAndSkipsWhatGoSkips(t *testing.T) {
	t.Parallel()
	found, err := modules.Find(lay(t, skippedKinds))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".", "azazel", "azazel/bin/keep", "ferruccio",
		"ferruccio/native"}
	if got := relsOf(found); !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
}

// the module path and go line are read from each go.mod.
func TestFindReadsModulePathAndGoLine(t *testing.T) {
	t.Parallel()
	found, err := modules.Find(lay(t, skippedKinds))
	if err != nil {
		t.Fatal(err)
	}
	if found[0].Path != "example.com/root" || found[0].Go != "1.27" {
		t.Errorf("root read as %+v", found[0])
	}
	if found[1].Path != "example.com/root/azazel" {
		t.Errorf("azazel path %q", found[1].Path)
	}
	bare := lay(t, map[string]string{"go.mod": "module m\n"})
	only, err := modules.Find(bare)
	if err != nil || only[0].Go != "" {
		t.Errorf("a go.mod with no go line: %+v, %v", only, err)
	}
}

// a tree with nested modules and no root go.mod has no root module.
func TestFindNeedsNoRootGoMod(t *testing.T) {
	t.Parallel()
	root := lay(t, map[string]string{
		"b/go.mod": modFor("example.com/b"),
		"a/go.mod": modFor("example.com/a"),
	})
	found, err := modules.Find(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := relsOf(found); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("modules %v", got)
	}
	none, err := modules.Find(lay(t, map[string]string{"x.go": ""}))
	if err != nil || len(none) != 0 {
		t.Errorf("a tree with no go.mod: %v, %v", none, err)
	}
}

// a go.mod go cannot read is an error that names its directory.
func TestFindNamesTheDirectoryOfAGarbledGoMod(t *testing.T) {
	t.Parallel()
	root := lay(t, map[string]string{
		"go.mod":         modFor("example.com/root"),
		"azazel/go.mod":  "module\n",
		"ferruccio/x.go": "",
	})
	_, err := modules.Find(root)
	if err == nil || !strings.Contains(err.Error(), "modules: azazel: ") {
		t.Errorf("a garbled go.mod: %v", err)
	}
}

// the walk Find stands on reads no go.mod, so a garbled one is listed.
func TestDirsListsAGarbledGoMod(t *testing.T) {
	t.Parallel()
	root := lay(t, map[string]string{"azazel/go.mod": "module\n"})
	dirs, err := modules.Dirs(root)
	if err != nil || !slices.Equal(dirs, []string{"azazel"}) {
		t.Errorf("dirs %v, %v", dirs, err)
	}
}

// layout is the modules of a repository with two nested.
var layout = []modules.Module{
	{Rel: "."}, {Rel: "azazel"}, {Rel: "azazel/inner"},
}

// Of gives a file to the longest module that holds it.
func TestOfGivesTheNestedModuleOverTheRoot(t *testing.T) {
	t.Parallel()
	for rel, want := range map[string]string{
		"main.go":              ".",
		".":                    ".",
		"azazel":               "azazel",
		"azazel/a.go":          "azazel",
		"azazel/deep/a.go":     "azazel",
		"azazel/inner/b.go":    "azazel/inner",
		"azazelx/a.go":         ".",
		"azazel/innerest/b.go": "azazel",
	} {
		got, owned := modules.Of(layout, rel)
		if !owned || got.Rel != want {
			t.Errorf("%s owned by %q (%v), want %q", rel, got.Rel, owned,
				want)
		}
	}
}

// a file in no module has no owner, and azazelx is not azazel's.
func TestOfIsFalseOutsideEveryModule(t *testing.T) {
	t.Parallel()
	nested := layout[1:]
	if got, owned := modules.Of(nested, "main.go"); owned {
		t.Errorf("main.go owned by %q with no root module", got.Rel)
	}
	if got, owned := modules.Of(nested, "azazelx/a.go"); owned {
		t.Errorf("azazelx/a.go owned by %q, a sibling by name", got.Rel)
	}
	if _, owned := modules.Of(nil, "a.go"); owned {
		t.Error("a.go owned with no modules at all")
	}
}
