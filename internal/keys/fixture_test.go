package keys_test

import (
	"maps"
	"path"
	"testing/fstest"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/keys"
)

// world is a module as go list would describe it, and its files.
type world struct {
	files    fstest.MapFS
	pkgs     []keys.Package
	version  string
	settings map[string]string
	ask      keys.Asked
	env      map[string]string
}

const rapidImport = "pgregory.net/rapid"

var mainModule = &keys.Mod{Path: "ex", Dir: "/r", Main: true}

// text is a file of a module.
func text(s string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(s), ModTime: time.Unix(1, 0)}
}

// addTested adds a package and what go list adds with its tests: the
// variant built for them and the generated main, which links deps.
func (w *world) addTested(pkg keys.Package, deps ...string) {
	pkg.Module = mainModule
	pkg.Dir = "/r/" + pkg.ImportPath[len("ex/"):]
	w.pkgs = append(w.pkgs, pkg)
	path := pkg.ImportPath
	built := "[" + path + ".test]"
	variant := pkg
	variant.ImportPath = path + " " + built
	variant.ForTest = path
	external := keys.Package{
		ImportPath: path + "_test " + built, ForTest: path,
		Module: mainModule,
	}
	linked := append([]string{
		variant.ImportPath, external.ImportPath,
	}, deps...)
	main := keys.Package{
		ImportPath: path + ".test", Module: mainModule, Deps: linked,
	}
	w.pkgs = append(w.pkgs, variant, external, main)
}

// pkg is the plain entry for a package, to change.
func (w *world) pkg(path string) *keys.Package {
	for i := range w.pkgs {
		if w.pkgs[i].ImportPath == path {
			return &w.pkgs[i]
		}
	}
	panic("no package " + path)
}

// newWorld is three packages and a dependency outside the module: a,
// which links b and the dependency and has tests of every sort, b,
// which has tests, and lonely, which links nothing.
func newWorld() *world {
	w := &world{
		version: "go1.27.3",
		settings: map[string]string{
			"GOFLAGS": "", "GOOS": "linux", "GOARCH": "amd64",
			"CGO_ENABLED": "1", "GOEXPERIMENT": "", "GOARM64": "v8.0",
		},
		env: map[string]string{"CI": "1", "HOME": "/h"},
		files: fstest.MapFS{
			"go.mod":                 text("module ex\n"),
			"a/a.go":                 text("package a\n"),
			"a/a.c":                  text("int a;\n"),
			"a/a_test.go":            text("package a\n"),
			"a/x_test.go":            text("package a_test\n"),
			"a/msg.txt":              text("hello\n"),
			"a/t.txt":                text("t\n"),
			"a/x.txt":                text("x\n"),
			"a/README.md":            text("read me\n"),
			"a/testdata/in.txt":      text("in\n"),
			"a/testdata/sub/deep.go": text("deep\n"),
			"b/b.go":                 text("package b\n"),
			"b/b.txt":                text("b\n"),
			"b/b_test.go":            text("package b\n"),
			"b/testdata/b.txt":       text("b\n"),
			"lonely/l.go":            text("package lonely\n"),
			"lonely/l_test.go":       text("package lonely\n"),
		},
	}
	w.addTested(keys.Package{
		ImportPath: "ex/a", GoFiles: []string{"a.go"},
		CFiles:          []string{"a.c"},
		TestGoFiles:     []string{"a_test.go"},
		XTestGoFiles:    []string{"x_test.go"},
		EmbedFiles:      []string{"msg.txt"},
		TestEmbedFiles:  []string{"t.txt"},
		XTestEmbedFiles: []string{"x.txt"},
		TestImports:     []string{"testing", rapidImport},
		Deps:            []string{"ex/b", "ext.com/z", "fmt"},
	}, "ex/b", "ext.com/z", "fmt")
	w.addTested(keys.Package{
		ImportPath: "ex/b", GoFiles: []string{"b.go"},
		EmbedFiles:  []string{"b.txt"},
		TestGoFiles: []string{"b_test.go"},
	})
	w.addTested(keys.Package{
		ImportPath: "ex/lonely", GoFiles: []string{"l.go"},
		TestGoFiles: []string{"l_test.go"},
		TestImports: []string{rapidImport},
	})
	w.pkgs = append(w.pkgs,
		keys.Package{
			ImportPath: "ext.com/z",
			Module:     &keys.Mod{Path: "ext.com/z", Version: "v1.0.0"},
		},
		keys.Package{ImportPath: "fmt"},
		keys.Package{
			ImportPath: "ex/dep", Dir: "/r/dep", DepOnly: true,
			Module: mainModule, TestGoFiles: []string{"d_test.go"},
		})
	w.ask = keys.Asked{
		Flags:       []string{"-race", "-short"},
		RapidChecks: 100,
		Environ:     []string{"CI"},
		Getenv: func(name string) (string, bool) {
			got, ok := w.env[name]
			return got, ok
		},
	}
	return w
}

// atTheRoot puts a copy of every file of the module at the root of its
// tree, by its name alone: where a package whose directory came out as
// nothing would find the files it names.
func (w *world) atTheRoot() {
	for name, file := range maps.Clone(w.files) {
		w.files[path.Base(name)] = file
	}
}

// try is every key of the world, made as For does, or what it said.
func (w *world) try(t gomock.TestHelper) ([]keys.Key, error) {
	t.Helper()
	list := NewMockLister(gomock.NewController(t))
	list.EXPECT().GoVersion("/r").Return(w.version, nil).AnyTimes()
	list.EXPECT().Settings("/r").Return(w.settings, nil).AnyTimes()
	list.EXPECT().List("/r").Return(w.pkgs, nil).AnyTimes()
	return keys.For(w.files, list, "/r", w.ask)
}

// keys are every key of the world, by package, made as For does.
func (w *world) keys(t gomock.TestHelper) map[string]keys.Key {
	t.Helper()
	got, err := w.try(t)
	if err != nil {
		t.Fatalf("%v", err)
	}
	byPackage := map[string]keys.Key{}
	for _, key := range got {
		byPackage[key.Package] = key
	}
	return byPackage
}
