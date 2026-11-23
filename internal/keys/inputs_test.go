package keys_test

import (
	"slices"
	"testing"
	"time"

	"github.com/janearc/game/internal/keys"
)

// change alters one thing of the world. moved is what Moved is to say
// of the key of pkg (ex/a when empty) after it: nothing when the thing
// is not an input.
type change struct {
	name  string
	pkg   string
	apply func(w *world)
	moved []string
}

// retext is a change to a file's bytes alone.
func retext(name string) func(*world) {
	return func(w *world) { w.files[name] = text("changed\n") }
}

// check applies the change and says what moved and whether Sum did.
func (c change) check(t *testing.T) {
	t.Helper()
	pkg := c.pkg
	if pkg == "" {
		pkg = "ex/a"
	}
	w := newWorld()
	before := w.keys(t)[pkg]
	c.apply(w)
	after := w.keys(t)[pkg]
	var got []string
	for _, in := range after.Moved(before) {
		got = append(got, in.String())
	}
	if !slices.Equal(got, c.moved) {
		t.Errorf("moved %q, want %q", got, c.moved)
	}
	if same := after.Sum == before.Sum; same != (c.moved == nil) {
		t.Errorf("sum the same is %v, moved %q", same, c.moved)
	}
}

func run(t *testing.T, changes []change) {
	t.Helper()
	for _, c := range changes {
		t.Run(c.name, c.check)
	}
}

// each input is changed alone, and the key moves by that input.
func TestAntiEachInputMovesTheKey(t *testing.T) {
	t.Parallel()
	run(t, []change{
		{name: "go version", moved: []string{"GoVersion go"},
			apply: func(w *world) { w.version = "go1.27.4" }},
		{name: "a flag added", moved: []string{"Flag flags"},
			apply: func(w *world) { w.ask.Flags = append(w.ask.Flags, "-v") }},
		{name: "flags reordered", moved: []string{"Flag flags"},
			apply: func(w *world) { slices.Reverse(w.ask.Flags) }},
		{name: "rapid checks", moved: []string{"Rapid checks"},
			apply: func(w *world) { w.ask.RapidChecks++ }},
		{name: "a go file", moved: []string{"Source a/a.go"},
			apply: retext("a/a.go")},
		{name: "a test go file", moved: []string{"Source a/a_test.go"},
			apply: retext("a/a_test.go")},
		{name: "an external test go file",
			moved: []string{"Source a/x_test.go"},
			apply: retext("a/x_test.go")},
		{name: "a c file", moved: []string{"Source a/a.c"},
			apply: retext("a/a.c")},
		{name: "a linked package's go file",
			moved: []string{"Source b/b.go"}, apply: retext("b/b.go")},
	})
}

func TestAntiEmbeddedFilesMoveTheKey(t *testing.T) {
	t.Parallel()
	run(t, []change{
		{name: "embedded", moved: []string{"Embed a/msg.txt"},
			apply: retext("a/msg.txt")},
		{name: "embedded by the tests", moved: []string{"Embed a/t.txt"},
			apply: retext("a/t.txt")},
		{name: "embedded by the external tests",
			moved: []string{"Embed a/x.txt"}, apply: retext("a/x.txt")},
		{name: "embedded by a linked package",
			moved: []string{"Embed b/b.txt"}, apply: retext("b/b.txt")},
	})
}

func TestAntiTestdataMovesTheKey(t *testing.T) {
	t.Parallel()
	run(t, []change{
		{name: "a file", moved: []string{"Testdata a/testdata/in.txt"},
			apply: retext("a/testdata/in.txt")},
		{name: "a file deep down",
			moved: []string{"Testdata a/testdata/sub/deep.go"},
			apply: retext("a/testdata/sub/deep.go")},
		{name: "a file added", moved: []string{"Testdata a/testdata/new"},
			apply: retext("a/testdata/new")},
		{name: "a file removed",
			moved: []string{"Testdata a/testdata/in.txt"},
			apply: func(w *world) { delete(w.files, "a/testdata/in.txt") }},
	})
}

// the linked module's version, in go.mod and go.sum alone: no file of
// ours is touched.
func TestAntiALinkedModulesVersionMovesTheKey(t *testing.T) {
	t.Parallel()
	bump := func(w *world) {
		w.pkg("ext.com/z").Module.Version = "v1.0.1"
		w.files["go.mod"] = text("module ex\nrequire ext.com/z v1.0.1\n")
		w.files["go.sum"] = text("ext.com/z v1.0.1 h1:x=\n")
	}
	replace := func(w *world) {
		w.pkg("ext.com/z").Module.Replace = &keys.Mod{Path: "../z"}
	}
	rereplace := func(w *world) {
		w.pkg("ext.com/z").Module.Replace = &keys.Mod{
			Path: "ext.com/y", Version: "v2.0.0",
		}
	}
	run(t, []change{
		{name: "version", moved: []string{"Module ext.com/z"}, apply: bump},
		// a replacement by a directory has no version: the module is
		// named as one whose files are not seen
		{name: "replaced", moved: []string{
			"Module ext.com/z", "Module ext.com/z (unversioned)",
		}, apply: replace},
		{name: "replaced by a version", moved: []string{"Module ext.com/z"},
			apply: rereplace},
	})
}

func TestAntiAnEnvironmentVariableMovesTheKey(t *testing.T) {
	t.Parallel()
	run(t, []change{
		{name: "value", moved: []string{"Environ CI"},
			apply: func(w *world) { w.env["CI"] = "2" }},
		{name: "unset", moved: []string{"Environ CI"},
			apply: func(w *world) { delete(w.env, "CI") }},
		{name: "empty", moved: []string{"Environ CI"},
			apply: func(w *world) { w.env["CI"] = "" }},
		{name: "another named", moved: []string{"Environ HOME"},
			apply: func(w *world) {
				w.ask.Environ = append(w.ask.Environ, "HOME")
				w.env["HOME"] = "/other"
			}},
	})
}

func TestAntiUnsetIsNotEmpty(t *testing.T) {
	t.Parallel()
	unset, empty := newWorld(), newWorld()
	delete(unset.env, "CI")
	empty.env["CI"] = ""
	if unset.keys(t)["ex/a"].Sum == empty.keys(t)["ex/a"].Sum {
		t.Error("an unset variable and an empty one keyed alike")
	}
}

// what is not an input leaves the key as it was.
func TestAntiNonInputsLeaveTheKey(t *testing.T) {
	t.Parallel()
	run(t, []change{
		{name: "a file's time", apply: func(w *world) {
			w.files["a/a.go"].ModTime = time.Unix(99, 0)
		}},
		{name: "a file touched, same bytes", apply: func(w *world) {
			w.files["a/a.go"] = text("package a\n")
		}},
		{name: "a linked package's test file", apply: retext("b/b_test.go")},
		{name: "a linked package's testdata",
			apply: retext("b/testdata/b.txt")},
		{name: "a sibling nothing links", apply: retext("lonely/l.go")},
		{name: "a file go does not list", apply: retext("a/README.md")},
		{name: "go.mod alone", apply: retext("go.mod")},
		{name: "a variable not named",
			apply: func(w *world) { w.env["HOME"] = "/other" }},
		{name: "rapid checks, for a package without rapid",
			pkg: "ex/b", apply: func(w *world) { w.ask.RapidChecks++ }},
	})
}

func TestAntiAPackagesOwnTestFileMovesItsKey(t *testing.T) {
	t.Parallel()
	run(t, []change{{
		name: "b's test file", pkg: "ex/b",
		moved: []string{"Source b/b_test.go"}, apply: retext("b/b_test.go"),
	}, {
		name: "the lonely package's rapid count", pkg: "ex/lonely",
		moved: []string{"Rapid checks"},
		apply: func(w *world) { w.ask.RapidChecks = 5 },
	}})
}

// each build setting is changed alone: every package's key moves by
// that setting, and by nothing else.
func TestAntiEachBuildSettingMovesEveryKey(t *testing.T) {
	t.Parallel()
	to := map[string]string{
		"GOFLAGS": "-tags=other", "GOOS": "darwin", "GOARCH": "arm64",
		"CGO_ENABLED": "0", "GOEXPERIMENT": "cgocheck2", "GOARM64": "v8.1",
	}
	for name, value := range to {
		for _, pkg := range []string{"ex/a", "ex/b", "ex/lonely"} {
			run(t, []change{{
				name: name + " " + pkg, pkg: pkg,
				moved: []string{"Build " + name},
				apply: func(w *world) { w.settings[name] = value },
			}})
		}
	}
}

// settings that are as they were move nothing.
func TestAntiBuildSettingsAsTheyWereMoveNothing(t *testing.T) {
	t.Parallel()
	run(t, []change{
		{name: "set again, the same", apply: func(w *world) {
			w.settings["GOOS"] = "linux"
			w.settings["GOFLAGS"] = ""
		}},
		{name: "another variable's value", apply: func(w *world) {
			w.env["HOME"] = "/other"
		}},
	})
}

// an empty setting is a setting: GOFLAGS empty and GOFLAGS with a
// word are two keys, and so are two settings that swap values.
func TestAntiBuildSettingsAreToldApartByName(t *testing.T) {
	t.Parallel()
	one, two := newWorld(), newWorld()
	one.settings["GOOS"], one.settings["GOARCH"] = "linux", "amd64"
	two.settings["GOOS"], two.settings["GOARCH"] = "amd64", "linux"
	if one.keys(t)["ex/a"].Sum == two.keys(t)["ex/a"].Sum {
		t.Error("two settings that swapped values keyed alike")
	}
}
