package fingerprint_test

import (
	"bytes"
	"slices"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/fingerprint"
	"github.com/janearc/game/internal/modules"
)

// the paths of a repository like slayer's: the nested module's path
// extends the root's, and its directory is not the end of its path.
const (
	slayerPath = "github.com/janearc/slayer"
	azazelPath = slayerPath + "/azazel"
	nativePath = "example.com/native"
	azazelDir  = "tools/azazel"
)

// twoModules is the root module, the nested one whose path extends it,
// and one of a path of its own.
var twoModules = []modules.Module{
	{Rel: modules.Root, Path: slayerPath},
	{Rel: azazelDir, Path: azazelPath},
	{Rel: "native", Path: nativePath},
}

// a file the profile names is named from the repository root by the
// module of the longest path that holds it.
func TestDirOfFileInNamesFilesFromTheRepositoryRoot(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]string{
		slayerPath + "/one.go":      ".",
		slayerPath + "/a/b/two.go":  "a/b",
		azazelPath + "/x.go":        azazelDir,
		azazelPath + "/sub/y.go":    azazelDir + "/sub",
		nativePath + "/n.go":        "native",
		nativePath + "/deep/m/n.go": "native/deep/m",
	} {
		if got, ok := fingerprint.DirOfFileIn(file, twoModules); !ok ||
			got != want {
			t.Errorf("%s: %q %v, want %q", file, got, ok, want)
		}
	}
}

// the anti-test: a file of no module, one with no folder, and one whose
// path only begins like a module's, are in none.
func TestAntiDirOfFileInRefusesAFileOfNoModule(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"example.com/other/x.go", "x.go",
		nativePath + "x/n.go"} {
		if got, ok := fingerprint.DirOfFileIn(file, twoModules); ok {
			t.Errorf("%s is in a module as %q", file, got)
		}
	}
}

// what go test said of every module is read, each package named from the
// repository root; a package of no module is not a result.
func TestParseResultsInReadsEveryModule(t *testing.T) {
	t.Parallel()
	said := "ok  \t" + slayerPath + "/a\t0.1s\n" +
		"FAIL\t" + azazelPath + "\t0.2s\n" +
		"ok  \t" + nativePath + "\t(cached)\n" +
		"ok  \texample.com/other\t0.3s\n"
	want := []fingerprint.Result{{Dir: "a", Passed: true, Took: "0.1s"},
		{Dir: azazelDir, Took: "0.2s"},
		{Dir: "native", Passed: true, Took: "(cached)"}}
	if got := fingerprint.ParseResultsIn(said, twoModules); !slices.Equal(
		got, want) {
		t.Errorf("results %+v, want %+v", got, want)
	}
}

// nestedPlan keys a package of the root and the nested module's own.
func nestedPlan() fingerprint.Plan {
	return fingerprint.Plan{Module: slayerPath, Modules: twoModules,
		Keys: map[string]fingerprint.Keyed{
			slayerPath + "/a": {Sum: "keyA", Reusable: true},
			azazelPath:        {Sum: "keyZ", Reusable: true}}}
}

// a take of a repository of nested modules seals each package under its
// directory from the root, and the next take gives that directory back
// with the statements filed: the mock expects one run only.
func TestATakeOfNestedModulesSealsByTheirDirectories(t *testing.T) {
	store, _ := opened(t)
	tests := NewMockTests(gomock.NewController(t))
	tests.EXPECT().Run([]string{slayerPath + "/a", azazelPath}).Return(
		"ok  \t"+slayerPath+"/a\t0.1s\nok  \t"+azazelPath+"\t0.2s\n",
		[]fingerprint.Cover{{Dir: "a", Statements: 4, Covered: 4},
			{Dir: azazelDir, Statements: 5, Covered: 2}}, nil)
	_, err := fingerprint.Take(store, nestedPlan(), tests, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	again, err := fingerprint.Take(store, nestedPlan(), tests,
		&bytes.Buffer{})
	want := []fingerprint.Cover{{Dir: "a", Statements: 4, Covered: 4},
		{Dir: azazelDir, Statements: 5, Covered: 2}}
	if err != nil || !slices.Equal(again.Covers, want) ||
		len(again.Reused) != len(want) {
		t.Errorf("second take: %v, covers %+v, reused %v", err,
			again.Covers, again.Reused)
	}
}
