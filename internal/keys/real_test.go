package keys_test

// These tests ask the keys and go the same question about the same
// planted change, and compare. doc/game5-keys.md, "keys against go",
// says what they find.

import (
	"bytes"
	"fmt"
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
)

// realVar is the variable a's test reads.
const realVar = "REAL_KEYS_VAR"

// rapidChecks is the count of rapid checks the module is run with.
const rapidChecks = 100

// profile is the cover profile's name, as a flag has it.
const profile = "-coverprofile"

// module is the fixture: a directory, and how its tests are run.
type module struct {
	dir     string
	line    string
	home    string
	flags   []string
	checks  int
	environ []string
	// planting is whether writes are changes, and made counts them.
	planting bool
	made     int
}

// fixture is the files of the module, by path.
func fixture(line string) map[string]string {
	return map[string]string{
		"go.mod": "module real\n\ngo " + line + "\n\n" +
			"require (\n\text.example/dep v1.0.0\n" +
			"\text.example/out v1.0.0\n" +
			"\tpgregory.net/rapid v1.0.0\n)\n\n" +
			"replace ext.example/dep => ./ext/dep\n" +
			"replace ext.example/out => ../out\n" +
			"replace pgregory.net/rapid => ./ext/rapid\n",
		"ext/dep/go.mod": "module ext.example/dep\n\ngo " + line + "\n",
		"ext/dep/dep.go": "package dep\n\nconst Name = \"dep\"\n",
		// outside the tree, beside it: nothing is read from there
		"../out/go.mod": "module ext.example/out\n\ngo " + line + "\n",
		"../out/out.go": "package out\n\nconst Name = \"out\"\n",
		"ext/rapid/go.mod": "module pgregory.net/rapid\n\ngo " + line +
			"\n",
		"ext/rapid/rapid.go": "package rapid\n\nconst Stand = \"in\"\n",
		"a/a.go": "package a\n\nimport (\n\t_ \"embed\"\n" +
			"\t\"strings\"\n\n\t\"ext.example/dep\"\n" +
			"\t\"ext.example/out\"\n" +
			"\t\"real/b\"\n)\n\n//go:embed note.txt\nvar note string\n\n" +
			"func Name() string {\n" +
			"\treturn \"a:\" + b.Name() + dep.Name + out.Name +\n" +
			"\t\tstrings.TrimSpace(note)\n}\n",
		"a/note.txt": "note\n",
		"a/tagged.go": "//go:build other\n\npackage a\n\n" +
			"const Tagged = true\n",
		"a/a_test.go": "package a\n\nimport (\n\t\"os\"\n" +
			"\t\"testing\"\n)\n\nfunc TestA(t *testing.T) {\n" +
			"\t_ = os.Getenv(\"" + realVar + "\")\n" +
			"\tif Name() == \"\" {\n\t\tt.Fatal(\"empty\")\n\t}\n}\n",
		"b/b.go": "package b\n\nimport (\n\t_ \"embed\"\n" +
			"\t\"strings\"\n)\n\n//go:embed msg.txt\n" +
			"var msg string\n\nfunc Name() string {\n" +
			"\treturn strings.TrimSpace(msg)\n}\n",
		"b/msg.txt": "hello\n",
		"b/b_test.go": "package b\n\nimport (\n\t\"os\"\n" +
			"\t\"testing\"\n)\n\nfunc TestB(t *testing.T) {\n" +
			"\tdata, err := os.ReadFile(\"testdata/in.txt\")\n" +
			"\tif err != nil || len(data) == 0 {\n" +
			"\t\tt.Fatal(\"no data\")\n\t}\n}\n",
		"b/testdata/in.txt": "data\n",
		"c/c.go":            "package c\n\nvar Name = \"c\"\n",
		"c/c_test.go": "package c\n\nimport (\n\t\"testing\"\n\n" +
			"\t\"pgregory.net/rapid\"\n)\n\nfunc TestC(t *testing.T) {\n" +
			"\tt.Log(rapid.Stand)\n\tif Name == \"\" {\n" +
			"\t\tt.Fatal(\"empty\")\n\t}\n}\n",
	}
}

// goBin finds the Go toolchain selected for this module.
func goBin(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOROOT").CombinedOutput()
	if err != nil {
		t.Fatalf("go env GOROOT: %v: %s", err, out)
	}
	return filepath.Join(strings.TrimSpace(string(out)), "bin")
}

// goOut runs go in dir and gives back what it printed.
func goOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("go %v: %v", args, err)
	}
	return strings.TrimSpace(out.String())
}

// newModule makes the fixture and the go it is run by: the go the test
// selected for the module, with its own cache, no network, and nothing from
// the environment that would change what it does.
func newModule(t *testing.T) *module {
	t.Helper()
	t.Setenv("PATH", goBin(t)+string(filepath.ListSeparator)+
		os.Getenv("PATH"))
	t.Setenv("GOCACHE", t.TempDir())
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOENV", "off")
	t.Setenv(realVar, "")
	os.Unsetenv(realVar)
	dir := filepath.Join(t.TempDir(), "mod")
	got := goOut(t, t.TempDir(), "env", "GOVERSION")
	line := strings.TrimPrefix(got, "go")
	m := &module{dir: dir, line: line, home: line}
	m.reset()
	return m
}

// reset is the fixture as it was, and the way it is run.
func (m *module) reset() {
	m.planting = false
	m.line = m.home
	os.RemoveAll(m.dir)
	for name, text := range fixture(m.line) {
		m.write(name, text)
	}
	m.flags = []string{"test"}
	m.checks = rapidChecks
	m.environ = []string{realVar}
}

// write is a file's bytes, made.
func (m *module) write(name, text string) {
	at := filepath.Join(m.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
		panic(err)
	}
	if err := os.Chtimes(at, m.stamp(), m.stamp()); err != nil {
		panic(err)
	}
}

// stamp is the time a file written now is given. go does not give back
// a result when a file a test opened is under two seconds old, and
// keeps the time of the ones it did, so every file is old, and a changed
// one has a time of its own.
func (m *module) stamp() time.Time {
	then := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	if !m.planting {
		return then
	}
	m.made++
	return then.Add(time.Duration(m.made) * time.Hour)
}

// touch gives a file a new time and its bytes as they were.
func (m *module) touch(name string) {
	at := filepath.Join(m.dir, filepath.FromSlash(name))
	if err := os.Chtimes(at, m.stamp(), m.stamp()); err != nil {
		panic(err)
	}
}

// edit is a file with one piece of its text replaced.
func (m *module) edit(name, from, to string) {
	at := filepath.Join(m.dir, filepath.FromSlash(name))
	data, err := os.ReadFile(at)
	if err != nil || !strings.Contains(string(data), from) {
		panic("cannot edit " + name)
	}
	m.write(name, strings.Replace(string(data), from, to, 1))
}

// asked is what check says about the run, as testsAsked does: the
// words of go test with the profile's path left out.
func (m *module) asked() keys.Asked {
	words := make([]string, count.Nothing, len(m.flags))
	for _, word := range m.flags {
		if strings.HasPrefix(word, profile+"=") {
			word = profile
		}
		words = append(words, word)
	}
	return keys.Asked{Flags: words, RapidChecks: m.checks,
		Environ: m.environ}
}

// keys is the key of each package, by import path, made with the real
// lister.
func (m *module) keys(t *testing.T) map[string]keys.Key {
	t.Helper()
	made, err := keys.For(os.DirFS(m.dir), keys.Go(), m.dir, m.asked())
	if err != nil {
		t.Fatalf("keys: %v", err)
	}
	got := map[string]keys.Key{}
	for _, key := range made {
		got[key.Package] = key
	}
	return got
}

// test runs go test as check does, the packages whose tests import
// rapid apart with their count of checks, and says which packages it
// printed as cached.
func (m *module) test(t *testing.T) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	m.group(t, got, nil, "real/a", "real/b")
	m.group(t, got, []string{
		fmt.Sprintf("-ldflags=-X=game.rapidChecks=%d", m.checks),
	}, "real/c")
	return got
}

// group is one go test of some packages, its lines read into got.
func (m *module) group(
	t *testing.T, got map[string]bool, extra []string, pkgs ...string,
) {
	t.Helper()
	args := slices.Concat(m.flags, extra, pkgs)
	cmd := exec.Command("go", args...)
	cmd.Dir = m.dir
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("RAPID_CHECKS=%d", m.checks))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("go %v: %v\n%s", args, err, out.String())
	}
	for _, line := range strings.Split(out.String(), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) > 2 && strings.TrimSpace(fields[0]) == "ok" {
			got[fields[1]] = strings.Contains(line, "(cached)")
		}
	}
}

// scenario is one planted change, and what each side is to say.
type scenario struct {
	name string
	// setup changes how the module is run, before it is first run.
	setup func(t *testing.T, m *module)
	// plant changes one thing.
	plant func(t *testing.T, m *module)
	// moved is what Moved is to name, by package: the keys' answer.
	moved map[string][]string
	// ran is the packages go is to run again: go's answer.
	ran []string
	// has and lacks are inputs, as Moved prints them, that the key of
	// real/a is and is not to have after the change.
	has, lacks []string
}

// packages are the module's three, in order.
var packages = []string{"real/a", "real/b", "real/c"}

// onlyOn is the keys' answer for a change that moves one input of each
// of the packages.
func onlyOn(input string, pkgs ...string) map[string][]string {
	got := map[string][]string{}
	for _, pkg := range pkgs {
		got[pkg] = []string{input}
	}
	return got
}

// compare runs the scenario: the keys before, go's run of them, the
// change, then the keys and go again, each side judged on its own.
func (s scenario) compare(t *testing.T, m *module) {
	m.reset()
	if s.setup != nil {
		s.setup(t, m)
	}
	before := m.keys(t)
	for pkg, cached := range m.test(t) {
		if !cached {
			t.Fatalf("%s is not cached before the change", pkg)
		}
	}
	m.planting = true
	s.plant(t, m)
	after := m.keys(t)
	ran := m.test(t)
	var inputs []string
	for _, in := range after["real/a"].Inputs {
		inputs = append(inputs, in.String())
	}
	for _, name := range s.has {
		if !slices.Contains(inputs, name) {
			t.Errorf("keys: real/a lacks %q, has %q", name, inputs)
		}
	}
	for _, name := range s.lacks {
		if slices.Contains(inputs, name) {
			t.Errorf("keys: real/a has %q", name)
		}
	}
	for _, pkg := range packages {
		var got []string
		for _, in := range after[pkg].Moved(before[pkg]) {
			got = append(got, in.String())
		}
		if !slices.Equal(got, s.moved[pkg]) {
			t.Errorf("keys: %s moved %q, want %q", pkg, got,
				s.moved[pkg])
		}
		if same := after[pkg].Sum == before[pkg].Sum; same !=
			(len(s.moved[pkg]) == count.Nothing) {
			t.Errorf("keys: %s sum the same is %v, moved %q", pkg,
				same, got)
		}
		if again := !ran[pkg]; again != slices.Contains(s.ran, pkg) {
			t.Errorf("go: %s ran again is %v, want %v", pkg, again,
				slices.Contains(s.ran, pkg))
		}
	}
}

// other is a toolchain in the module cache that is not the one this
// test was built by, found without the network. "" when there is none.
func other(t *testing.T) string {
	t.Helper()
	cache := goOut(t, t.TempDir(), "env", "GOMODCACHE")
	have := goOut(t, t.TempDir(), "env", "GOVERSION")
	found, _ := filepath.Glob(filepath.Join(cache, "golang.org",
		"toolchain@v0.0.1-go*."+runtime.GOOS+"-"+runtime.GOARCH))
	for _, path := range found {
		_, name, _ := strings.Cut(filepath.Base(path), "-go")
		name, _, _ = strings.Cut(name, "."+runtime.GOOS)
		name = "go" + name
		if name != have && version.IsValid(name) {
			return name
		}
	}
	return ""
}

// level is the variable of the architecture level go builds this
// machine's tests with, and a value other than its default: "" when
// this machine's architecture is not known here.
func level() (name, other string) {
	switch runtime.GOARCH {
	case "arm64":
		return "GOARM64", "v8.1"
	case "amd64":
		return "GOAMD64", "v3"
	}
	return "", ""
}

// levelName is the name of level's variable.
func levelName() string {
	name, _ := level()
	return name
}

// realGo is every scenario, and the findings among them.
func realScenarios(t *testing.T) []scenario {
	aTest := "a/a_test.go"
	return []scenario{
		{name: "the go version", plant: func(t *testing.T, m *module) {
			name := other(t)
			if name == "" {
				t.Skip("no other toolchain in the module cache")
			}
			t.Setenv("GOTOOLCHAIN", name)
			if version.Compare(name, "go"+m.line) < 0 {
				m.line = strings.Join(strings.SplitN(
					strings.TrimPrefix(name, "go"), ".", 3)[:2], ".")
				for file, text := range fixture(m.line) {
					if strings.HasSuffix(file, "go.mod") {
						m.write(file, text)
					}
				}
			}
		},
			moved: onlyOn("GoVersion go", packages...),
			ran:   packages},
		{name: "a flag go test is given", plant: func(
			t *testing.T, m *module) {
			m.flags = append(m.flags, "-short")
		},
			moved: onlyOn("Flag flags", packages...), ran: packages},
		{name: "the cover profile", plant: func(
			t *testing.T, m *module) {
			m.flags = append(m.flags, profile+"=cover.out")
		},
			moved: onlyOn("Flag flags", packages...), ran: packages},
		{name: "count one", plant: func(t *testing.T, m *module) {
			m.flags = append(m.flags, "-count=1")
		},
			moved: onlyOn("Flag flags", packages...), ran: packages},
		{name: "rapid's count of checks", plant: func(
			t *testing.T, m *module) {
			m.checks = rapidChecks * 5
		},
			moved: onlyOn("Rapid checks", "real/c"),
			ran:   []string{"real/c"}},
		{name: "own source", plant: func(t *testing.T, m *module) {
			m.edit("a/a.go", `"a:"`, `"a2:"`)
		},
			moved: onlyOn("Source a/a.go", "real/a"),
			ran:   []string{"real/a"}},
		{name: "own test source", plant: func(t *testing.T, m *module) {
			m.edit(aTest, "empty", "empty again")
		},
			moved: onlyOn("Source "+aTest, "real/a"),
			ran:   []string{"real/a"}},
		{name: "a linked package's source", plant: func(
			t *testing.T, m *module) {
			m.edit("b/b.go", "TrimSpace(msg)", "TrimSpace(msg) + \"!\"")
		},
			moved: onlyOn("Source b/b.go", "real/a", "real/b"),
			ran:   []string{"real/a", "real/b"}},
		{name: "an embedded file of the package", plant: func(
			t *testing.T, m *module) {
			m.write("a/note.txt", "another note\n")
		},
			moved: onlyOn("Embed a/note.txt", "real/a"),
			ran:   []string{"real/a"}},
		{name: "an embedded file the test binary drops", plant: func(
			t *testing.T, m *module) {
			m.write("b/msg.txt", "goodbye\n")
		},
			moved: onlyOn("Embed b/msg.txt", "real/a", "real/b"),
			ran:   []string{"real/a"}},
		{name: "a comment and nothing else", plant: func(
			t *testing.T, m *module) {
			m.edit("a/a.go", "strings.TrimSpace(note)\n}\n",
				"strings.TrimSpace(note)\n}\n\n// a last comment.\n")
		},
			moved: onlyOn("Source a/a.go", "real/a")},
		{name: "a comment that moves a line", plant: func(
			t *testing.T, m *module) {
			m.edit("a/a.go", "func Name", "// Name is the name.\nfunc Name")
		},
			moved: onlyOn("Source a/a.go", "real/a"),
			ran:   []string{"real/a"}},
		{name: "a build tag in GOFLAGS", plant: func(
			t *testing.T, m *module) {
			t.Setenv("GOFLAGS", "-tags=other")
		},
			moved: map[string][]string{
				"real/a": {"Source a/tagged.go", "Build GOFLAGS"},
				"real/b": {"Build GOFLAGS"},
				"real/c": {"Build GOFLAGS"},
			},
			ran: packages},
		{name: "cgo turned off", plant: func(t *testing.T, m *module) {
			t.Setenv("CGO_ENABLED", "0")
		},
			moved: onlyOn("Build CGO_ENABLED", packages...),
			ran:   packages},
		{name: "an experiment", plant: func(t *testing.T, m *module) {
			t.Setenv("GOEXPERIMENT", "cgocheck2")
		},
			moved: onlyOn("Build GOEXPERIMENT", packages...),
			ran:   packages},
		{name: "an architecture level", plant: func(
			t *testing.T, m *module) {
			// go keys on the level of the architecture it builds for
			name, other := level()
			if name == "" {
				t.Skip("no architecture level known for " + runtime.GOARCH)
			}
			t.Setenv(name, other)
		},
			moved: onlyOn("Build "+levelName(), packages...),
			ran:   packages},
		{name: "anti: a file a build tag leaves out", plant: func(
			t *testing.T, m *module) {
			m.edit("a/tagged.go", "true", "false")
		}},
		{name: "a variable the caller did not name", setup: func(
			t *testing.T, m *module) {
			m.environ = nil
		}, plant: func(t *testing.T, m *module) {
			t.Setenv(realVar, t.Name())
		},
			ran: []string{"real/a"}},
		{name: "a file in the replaced directory, inside the tree",
			plant: func(t *testing.T, m *module) {
				m.edit("ext/dep/dep.go", `"dep"`, `"dep2"`)
			},
			moved: onlyOn("Source ext/dep/dep.go", "real/a"),
			ran:   []string{"real/a"}},
		{name: "a file in a replaced directory outside the tree",
			plant: func(t *testing.T, m *module) {
				m.edit("../out/out.go", `"out"`, `"out2"`)
			},
			has: []string{"Module ext.example/out (unversioned)"},
			ran: []string{"real/a"}},
		{name: "a new testdata file nothing reads", plant: func(
			t *testing.T, m *module) {
			m.write("b/testdata/new.txt", "new\n")
		},
			moved: onlyOn("Testdata b/testdata/new.txt", "real/b")},
		{name: "anti: a source file's time", plant: func(
			t *testing.T, m *module) {
			m.touch("a/a.go")
		}},
		{name: "anti: a testdata file's time", plant: func(
			t *testing.T, m *module) {
			m.touch("b/testdata/in.txt")
		},
			ran: []string{"real/b"}},
		{name: "anti: an embedded file's time", plant: func(
			t *testing.T, m *module) {
			m.touch("b/msg.txt")
		}},
		{name: "anti: a sibling nothing links", plant: func(
			t *testing.T, m *module) {
			m.edit("c/c.go", `"c"`, `"c2"`)
		},
			moved: onlyOn("Source c/c.go", "real/c"),
			ran:   []string{"real/c"}},
		{name: "anti: a dependency's test file", plant: func(
			t *testing.T, m *module) {
			m.edit("b/b_test.go", "no data", "no data at all")
		},
			moved: onlyOn("Source b/b_test.go", "real/b"),
			ran:   []string{"real/b"}},
		{name: "anti: a variable no one names or reads", plant: func(
			t *testing.T, m *module) {
			t.Setenv("REAL_KEYS_OTHER", "changed")
		}},
		{name: "anti: go.mod text that moves no version", plant: func(
			t *testing.T, m *module) {
			m.edit("go.mod", "module real\n", "module real\n\n// a note\n")
		}},
		{name: "anti: rapid's count with no change", plant: func(
			t *testing.T, m *module) {
			m.checks = rapidChecks
		}},
		{name: "a testdata file the test reads", plant: func(
			t *testing.T, m *module) {
			m.write("b/testdata/in.txt", "other data\n")
		},
			moved: onlyOn("Testdata b/testdata/in.txt", "real/b"),
			ran:   []string{"real/b"}},
		{name: "a linked module's version", plant: func(
			t *testing.T, m *module) {
			m.edit("go.mod", "dep v1.0.0", "dep v1.1.0")
		},
			moved: onlyOn("Module ext.example/dep", "real/a"),
			ran:   []string{"real/a"}},
		{name: "a variable the caller named", plant: func(
			t *testing.T, m *module) {
			t.Setenv(realVar, t.Name())
		},
			moved: onlyOn("Environ "+realVar, packages...),
			ran:   []string{"real/a"}},
		{name: "a vendored package edited", setup: vendorIt,
			plant: func(t *testing.T, m *module) {
				m.edit("vendor/ext.example/dep/dep.go", `"dep"`, `"dep patched"`)
			},
			moved: onlyOn("Source vendor/ext.example/dep/dep.go", "real/a"),
			ran:   []string{"real/a"}},
		{name: "anti: a vendored package only c links", setup: vendorIt,
			plant: func(t *testing.T, m *module) {
				m.edit("vendor/pgregory.net/rapid/rapid.go", `"in"`, `"out"`)
			},
			moved: onlyOn("Source vendor/pgregory.net/rapid/rapid.go",
				"real/c"),
			ran: []string{"real/c"}},
		{name: "anti: a vendored package's file the original has",
			setup: vendorIt, plant: func(t *testing.T, m *module) {
				m.edit("ext/dep/dep.go", `"dep"`, `"dep2"`)
			},
			// go builds what is in vendor/, and so do the keys
			lacks: []string{"Source ext/dep/dep.go"}},
		{name: "a workspace module inside the tree", setup: inWorkspace,
			plant: func(t *testing.T, m *module) {
				m.edit("ws/in/in.go", `"in"`, `"in2"`)
			},
			moved: onlyOn("Source ws/in/in.go", "real/a"),
			lacks: []string{"Module ws.example/in",
				"Module ws.example/in (unversioned)"},
			ran: []string{"real/a"}},
		{name: "a workspace module outside the tree", setup: inWorkspace,
			plant: func(t *testing.T, m *module) {
				m.edit("../ws-out/out.go", `"out"`, `"out2"`)
			},
			has: []string{"Module ws.example/out (unversioned)"},
			ran: []string{"real/a"}},
	}
}

// vendorIt vendors the fixture: go then builds what is in vendor/, and
// runs the packages once, as the change is to find them.
func vendorIt(t *testing.T, m *module) {
	t.Helper()
	goOut(t, m.dir, "mod", "vendor")
	m.test(t)
}

// inWorkspace makes the fixture a workspace of itself, a module inside
// it and a module beside it, and a links both.
func inWorkspace(t *testing.T, m *module) {
	t.Helper()
	m.write("go.work", "go "+m.line+"\n\nuse (\n\t.\n\t./ws/in\n"+
		"\t../ws-out\n)\n")
	m.write("ws/in/go.mod", "module ws.example/in\n\ngo "+m.line+"\n")
	m.write("ws/in/in.go", "package in\n\nconst Name = \"in\"\n")
	m.write("../ws-out/go.mod", "module ws.example/out\n\ngo "+m.line+"\n")
	m.write("../ws-out/out.go", "package out\n\nconst Name = \"out\"\n")
	m.edit("a/a.go", "\t\"real/b\"\n)", "\t\"real/b\"\n"+
		"\twsin \"ws.example/in\"\n\twsout \"ws.example/out\"\n)")
	m.edit("a/a.go", "out.Name +", "out.Name +\n\t\twsin.Name + wsout.Name +")
	// empty is go's own search for a go.work, up from the directory
	t.Setenv("GOWORK", "")
	m.test(t)
}

func TestRealEachInputMovesTheKeysAndGo(t *testing.T) {
	m := newModule(t)
	m.test(t)
	for _, s := range realScenarios(t) {
		t.Run(s.name, func(t *testing.T) { s.compare(t, m) })
	}
}
