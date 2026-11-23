package keys_test

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/keys"
)

func TestKindsAndInputsAreNamed(t *testing.T) {
	t.Parallel()
	in := keys.Input{Kind: keys.Testdata, Name: "a/testdata/x"}
	if in.String() != "Testdata a/testdata/x" {
		t.Errorf("an input is %q", in)
	}
	if keys.Environ.String() != "Environ" {
		t.Errorf("a kind is %q", keys.Environ)
	}
}

func TestForKeysEveryPackageWithTestsInOrder(t *testing.T) {
	t.Parallel()
	got := newWorld().keys(t)
	var names []string
	for name := range got {
		names = append(names, name)
	}
	slices.Sort(names)
	want := []string{"ex/a", "ex/b", "ex/lonely"}
	if !slices.Equal(names, want) {
		t.Errorf("keyed %q, want %q", names, want)
	}
}

func TestForListsKeysByImportPathAndInputsByKind(t *testing.T) {
	t.Parallel()
	w := newWorld()
	slices.Reverse(w.pkgs)
	list := NewMockLister(gomock.NewController(t))
	list.EXPECT().GoVersion("/r").Return(w.version, nil)
	list.EXPECT().Settings("/r").Return(w.settings, nil)
	list.EXPECT().List("/r").Return(w.pkgs, nil)
	got, err := keys.For(w.files, list, "/r", w.ask)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Package != "ex/a" || got[2].Package != "ex/lonely" {
		t.Errorf("keys are not in order: %v", got)
	}
	inputs := got[0].Inputs
	if !slices.IsSortedFunc(inputs, func(a, b keys.Input) int {
		return int(a.Kind) - int(b.Kind)
	}) {
		t.Errorf("inputs are not sorted by kind: %v", inputs)
	}
	if inputs[0].Kind != keys.GoVersion || len(got[0].Sum) != 64 {
		t.Errorf("first input %v, sum %q", inputs[0], got[0].Sum)
	}
}

func TestAKeyHasAnInputOfEachKindItHas(t *testing.T) {
	t.Parallel()
	has := map[keys.Kind]bool{}
	for _, in := range newWorld().keys(t)["ex/a"].Inputs {
		has[in.Kind] = true
	}
	for kind := keys.GoVersion; kind <= keys.Build; kind++ {
		if !has[kind] {
			t.Errorf("no input of kind %v", kind)
		}
	}
}

// rapid's count is no input of a package whose tests do not import it.
func TestAntiNoRapidInputWithoutRapid(t *testing.T) {
	t.Parallel()
	for _, in := range newWorld().keys(t)["ex/b"].Inputs {
		if in.Kind == keys.Rapid {
			t.Errorf("b has %v", in)
		}
	}
}

func TestAnExternalTestsRapidImportCounts(t *testing.T) {
	t.Parallel()
	w := newWorld()
	b := w.pkg("ex/b")
	b.XTestImports = []string{rapidImport}
	before := w.keys(t)["ex/b"]
	w.ask.RapidChecks++
	if len(w.keys(t)["ex/b"].Moved(before)) != 1 {
		t.Error("an external test's rapid count was not keyed")
	}
}

func TestANilGetenvReadsThisProcess(t *testing.T) {
	t.Setenv("KEYS_TEST_VARIABLE", "one")
	w := newWorld()
	w.ask.Getenv = nil
	w.ask.Environ = []string{"KEYS_TEST_VARIABLE"}
	before := w.keys(t)["ex/a"]
	t.Setenv("KEYS_TEST_VARIABLE", "two")
	if w.keys(t)["ex/a"].Sum == before.Sum {
		t.Error("this process's variable was not read")
	}
}

func TestMoved(t *testing.T) {
	t.Parallel()
	in := func(name, digest string) keys.Input {
		return keys.Input{Kind: keys.Source, Name: name, Digest: digest}
	}
	old := keys.Key{Inputs: []keys.Input{in("a", "1"), in("b", "1")}}
	now := keys.Key{Inputs: []keys.Input{in("b", "2"), in("c", "1")}}
	got := now.Moved(old)
	want := []keys.Input{in("a", "1"), in("b", "2"), in("c", "1")}
	if !slices.Equal(got, want) {
		t.Errorf("moved %v, want %v", got, want)
	}
	if len(now.Moved(now)) != 0 {
		t.Error("a key moved from itself")
	}
}

func TestForSaysWhyItCannotKey(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	cases := map[string]func(*world, *MockLister){
		"no go version": func(w *world, l *MockLister) {
			l.EXPECT().GoVersion("/r").Return("", boom)
		},
		"no settings": func(w *world, l *MockLister) {
			l.EXPECT().GoVersion("/r").Return("go1", nil)
			l.EXPECT().Settings("/r").Return(nil, boom)
		},
		"no list": func(w *world, l *MockLister) {
			l.EXPECT().GoVersion("/r").Return("go1", nil)
			l.EXPECT().Settings("/r").Return(w.settings, nil)
			l.EXPECT().List("/r").Return(nil, boom)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			list := NewMockLister(gomock.NewController(t))
			setup(newWorld(), list)
			if _, err := keys.For(nil, list, "/r", keys.Asked{}); err != boom {
				t.Errorf("err %v, want boom", err)
			}
		})
	}
}

func TestForRefusesWhatGoListLeftOut(t *testing.T) {
	t.Parallel()
	missing := func(w *world) {
		w.pkgs = slices.DeleteFunc(w.pkgs, func(p keys.Package) bool {
			return p.ImportPath == "ex/b.test"
		})
	}
	elsewhere := func(w *world) { w.pkg("ex/a").Dir = "x/../../../a" }
	linkedElsewhere := func(w *world) {
		w.pkg("ex/b").Dir = "rel/b"
	}
	gone := func(w *world) { delete(w.files, "a/a_test.go") }
	for name, spoil := range map[string]func(*world){
		"no generated main": missing, "a dir out of the module": elsewhere,
		"a linked dir out of the module": linkedElsewhere,
		"a file missing":                 gone,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld()
			spoil(w)
			list := NewMockLister(gomock.NewController(t))
			list.EXPECT().GoVersion("/r").Return("go1", nil)
			list.EXPECT().Settings("/r").Return(w.settings, nil)
			list.EXPECT().List("/r").Return(w.pkgs, nil)
			if _, err := keys.For(w.files, list, "/r", w.ask); err == nil {
				t.Error("keyed what go list left out")
			}
		})
	}
}

// brokenTestdata fails to read a testdata directory.
type brokenTestdata struct{ fs.FS }

func (b brokenTestdata) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == "a/testdata" {
		return nil, errors.New("unreadable")
	}
	return fs.ReadDir(b.FS, name)
}

func TestForRefusesUnreadableTestdata(t *testing.T) {
	t.Parallel()
	w := newWorld()
	list := NewMockLister(gomock.NewController(t))
	list.EXPECT().GoVersion("/r").Return("go1", nil)
	list.EXPECT().Settings("/r").Return(w.settings, nil)
	list.EXPECT().List("/r").Return(w.pkgs, nil)
	_, err := keys.For(brokenTestdata{w.files}, list, "/r", w.ask)
	if err == nil {
		t.Error("keyed a testdata it could not read")
	}
}

// evidence files keep a kind by its number, so no kind may be renumbered:
// a new one goes at the end.
func TestKindNumbersAreAsTheyWere(t *testing.T) {
	t.Parallel()
	was := []keys.Kind{
		keys.GoVersion, keys.Flag, keys.Rapid, keys.Source, keys.Embed,
		keys.Testdata, keys.Module, keys.Environ,
	}
	for number, kind := range was {
		if int(kind) != number {
			t.Errorf("%v is kind %d, was %d", kind, int(kind), number)
		}
	}
	if int(keys.Build) != len(was) || keys.Build.String() != "Build" {
		t.Errorf("Build is kind %d, %q", int(keys.Build), keys.Build)
	}
}

// the anti-test: a kind put in the middle would move the ones after it.
func TestAntiKindNumbersAreInTheOrderOfTheNames(t *testing.T) {
	t.Parallel()
	names := []string{"GoVersion", "Flag", "Rapid", "Source", "Embed",
		"Testdata", "Module", "Environ", "Build"}
	for number, name := range names {
		if got := keys.Kind(number).String(); got != name {
			t.Errorf("kind %d is %q, want %q", number, got, name)
		}
	}
}

// a package whose directory is not under its module's cannot be keyed,
// and the error says so. the files of every package are also at the
// root of the tree, so a key made of the root's files would be made
// without a word: only the error tells the two apart.
func TestForSaysWhyADirIsNotInItsModule(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(*world){
		"a package": func(w *world) {
			w.pkg("ex/a").Dir = "x/../../../a"
		},
		// no tests, so it is keyed only as what a links, and a's key is
		// the one that fails on it
		"a linked package": func(w *world) {
			b := w.pkg("ex/b")
			b.TestGoFiles = nil
			b.Dir = "rel/b"
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld()
			w.atTheRoot()
			spoil(w)
			got, err := w.try(t)
			if err == nil || !strings.Contains(err.Error(), "relative to") {
				t.Errorf("keyed %d packages, err %v", len(got), err)
			}
		})
	}
}

// the anti-test: with the copies at the root and every directory where
// it should be, the keys are made of the files in their directories.
func TestAntiACopyAtTheRootIsNotRead(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.atTheRoot()
	for pkg, key := range w.keys(t) {
		for _, in := range key.Inputs {
			if in.Kind <= keys.Rapid || in.Kind >= keys.Module {
				continue
			}
			if !strings.Contains(in.Name, "/") {
				t.Errorf("%s keyed %v, a file at the root", pkg, in)
			}
		}
	}
}

// a module input whose name ends " (unversioned)" is said so, as is a
// key that holds one.
func TestUnversionedNamesTheUnseenModule(t *testing.T) {
	t.Parallel()
	unseen := keys.Input{Kind: keys.Module,
		Name: "ext.example/out (unversioned)"}
	if !unseen.Unversioned() {
		t.Errorf("%v is not unversioned", unseen)
	}
	key := keys.Key{Inputs: []keys.Input{
		{Kind: keys.Source, Name: "a/a.go"}, unseen}}
	if !key.Unversioned() {
		t.Errorf("a key holding %v is not unversioned", unseen)
	}
}

// anti-test: a module that has a version, a file whose name ends the same
// way, and a key of those, are not unversioned, nor is a key of none.
func TestAntiUnversionedIsOnlyAModuleWithoutAVersion(t *testing.T) {
	t.Parallel()
	inputs := []keys.Input{
		{Kind: keys.Module, Name: "ext.example/out"},
		{Kind: keys.Source, Name: "a/x (unversioned)"},
	}
	for _, in := range inputs {
		if in.Unversioned() {
			t.Errorf("%v is unversioned", in)
		}
	}
	if (keys.Key{Inputs: inputs}).Unversioned() ||
		(keys.Key{}).Unversioned() {
		t.Errorf("a key of %v is unversioned", inputs)
	}
}
