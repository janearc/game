package keys_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/keys"
)

// write puts the files of a module in dir.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		at := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// the one test that runs go: a module of three packages, listed as go
// writes it, with test variants and the generated main among them.
func TestRealGoListsAModuleOfThreePackages(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"go.mod":         "module ex.com/m\n\ngo 1.27\n",
		"a/a.go":         "package a\nimport \"ex.com/m/b\"\nvar A = b.B\n",
		"a/a_test.go":    "package a\nimport \"testing\"\nfunc TestA(*testing.T) {}\n",
		"a/x_test.go":    "package a_test\nimport (\"testing\"; \"ex.com/m/c\")\nfunc TestX(*testing.T) { _ = c.C }\n",
		"a/testdata/one": "1",
		"b/b.go":         "package b\nvar B = 1\n",
		"c/c.go":         "package c\nimport \"ex.com/m/a\"\nvar C = a.A\n",
	})
	got, err := keys.For(os.DirFS(dir), keys.Go(), dir, keys.Asked{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Package != "ex.com/m/a" {
		t.Fatalf("keyed %v, want only a", got)
	}
	var names []string
	for _, in := range got[0].Inputs {
		if in.Kind != keys.GoVersion && in.Kind != keys.Flag &&
			in.Kind != keys.Build {
			names = append(names, in.String())
		}
	}
	want := []string{
		"Source a/a.go", "Source a/a_test.go", "Source a/x_test.go",
		"Source b/b.go", "Source c/c.go", "Testdata a/testdata/one",
	}
	if !slices.Equal(names, want) {
		t.Errorf("inputs %q, want %q", names, want)
	}
}

func TestRealGoSaysWhyItFailed(t *testing.T) {
	t.Setenv("GOWORK", "off")
	missing := filepath.Join(t.TempDir(), "nowhere")
	if _, err := keys.Go().GoVersion(missing); err == nil {
		t.Error("asked go in a directory that is not there")
	}
	if _, err := keys.Go().List(missing); err == nil {
		t.Error("listed a directory that is not there")
	}
}

func TestRealGoVersionIsGos(t *testing.T) {
	t.Setenv("GOWORK", "off")
	got, err := keys.Go().GoVersion(t.TempDir())
	if err != nil || len(got) < len("go1") || got[:2] != "go" {
		t.Errorf("go version %q, %v", got, err)
	}
}

func TestRealGoListOfAMissingImportFails(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"go.mod": "module ex.com/m\n\ngo 1.27\n",
		"a/a.go": "package a\nimport _ \"ex.com/m/nope\"\n",
	})
	if _, err := keys.Go().List(dir); err == nil {
		t.Error("listed a package that imports what is not there")
	}
}

// goSays is a Run that gives the same answer to every call, and keeps
// what it was asked.
type goSays struct {
	out    string
	err    error
	called [][]string
}

func (says *goSays) run(dir, name string, args ...string) (string, error) {
	says.called = append(says.called, append([]string{dir, name}, args...))
	return says.out, says.err
}

// every setting, in the order go env is asked for them.
var settingNames = []string{
	"GOFLAGS", "GOOS", "GOARCH", "CGO_ENABLED", "GOEXPERIMENT", "GO386",
	"GOAMD64", "GOARM", "GOARM64", "GOMIPS", "GOMIPS64", "GOPPC64",
	"GORISCV64", "GOWASM",
}

// answer is what go env says of the settings: a line each, in order,
// those not given empty.
func answer(given map[string]string) string {
	var out strings.Builder
	for _, name := range settingNames {
		out.WriteString(given[name] + "\n")
	}
	return out.String()
}

// the settings are asked for in one call of go env, and each line
// answers the name at its place in that call.
func TestSettingsAreOneCallOfGoEnv(t *testing.T) {
	t.Parallel()
	given := map[string]string{"GOFLAGS": "-tags=x", "GOOS": "linux",
		"GOARCH": "amd64", "CGO_ENABLED": "1", "GOAMD64": "v1"}
	says := &goSays{out: answer(given)}
	got, err := keys.Through(says.run).Settings("/m")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range settingNames {
		if got[name] != given[name] {
			t.Errorf("%s is %q, want %q", name, got[name], given[name])
		}
	}
	if len(got) != len(settingNames) {
		t.Errorf("%d settings, want %d", len(got), len(settingNames))
	}
	asked := [][]string{append([]string{"/m", "go", "env"},
		settingNames...)}
	if !reflect.DeepEqual(says.called, asked) {
		t.Errorf("asked %q, want %q", says.called, asked)
	}
}

// an empty GOFLAGS is the common answer, and its line is blank; the
// lines after it are not taken for the ones before.
func TestAntiAnEmptySettingIsStillALine(t *testing.T) {
	t.Parallel()
	says := &goSays{out: answer(map[string]string{"GOOS": "linux"})}
	got, err := keys.Through(says.run).Settings("/m")
	if err != nil || got["GOFLAGS"] != "" || got["GOOS"] != "linux" {
		t.Errorf("settings %v, %v", got, err)
	}
}

// go's failure is given back, and so is an answer that is not a line
// for each: a setting read from another's line would be a wrong key.
func TestSettingsSaysWhyItCannotRead(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	full := answer(nil)
	for name, says := range map[string]*goSays{
		"go failed": {out: full, err: boom},
		"no answer": {out: ""},
		"too short": {out: strings.TrimSuffix(full, "\n\n")},
		"too long":  {out: full + "extra\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := keys.Through(says.run).Settings("/m")
			if err == nil {
				t.Errorf("read %v from %q", got, says.out)
			}
			if name == "go failed" && !errors.Is(err, boom) {
				t.Errorf("err %v, want boom", err)
			}
		})
	}
}

// the anti-test: the full answer is read, so the refusals above are
// about the length and nothing else.
func TestAntiAFullAnswerIsRead(t *testing.T) {
	t.Parallel()
	says := &goSays{out: answer(nil)}
	if _, err := keys.Through(says.run).Settings("/m"); err != nil {
		t.Errorf("refused a full answer: %v", err)
	}
}

// go itself, asked in a directory, says each setting it was given.
func TestRealGoSaysTheSettingsItWasGiven(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOENV", "off")
	t.Setenv("GOFLAGS", "-tags=other")
	t.Setenv("GOOS", "plan9")
	t.Setenv("GOARCH", "386")
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("GOEXPERIMENT", "cgocheck2")
	t.Setenv("GO386", "softfloat")
	got, err := keys.Go().Settings(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"GOFLAGS": "-tags=other", "GOOS": "plan9",
		"GOARCH": "386", "CGO_ENABLED": "0", "GOEXPERIMENT": "cgocheck2",
		"GO386": "softfloat"}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("%s is %q, want %q", name, got[name], value)
		}
	}
	if len(got) != len(settingNames) {
		t.Errorf("%d settings, want %d", len(got), len(settingNames))
	}
}

// the anti-test: with none of them set go says GOFLAGS empty.
func TestAntiRealGoSaysNoGOFLAGSWhenNoneIsSet(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOENV", "off")
	t.Setenv("GOFLAGS", "")
	got, err := keys.Go().Settings(t.TempDir())
	if err != nil || got["GOFLAGS"] != "" || got["GOOS"] == "" {
		t.Errorf("settings %v, %v", got, err)
	}
}
