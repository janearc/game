package fingerprint_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/fingerprint"
	"github.com/janearc/game/internal/repo"
)

// head and tree are the hashes a mocked git says.
const (
	head = "0123456789abcdef0123456789abcdef01234567"
	tree = "89abcdef0123456789abcdef0123456789abcdef"
)

// statusWords are the words of the dirty check, as Walk gives git.
const statusWords = "status --porcelain -- . " +
	":(exclude,glob).game5/metrics/fingerprint-*.txt"

// git is what a mocked git says: its output by arguments, a command not
// named failing.
type git map[string]string

// at is a repository in a folder of the test's, with git mocked as the
// answers say. the files are written by the test.
func at(t *testing.T, answers git) (repo.Repo, string) {
	t.Helper()
	dir := t.TempDir()
	runner := NewMockRunner(gomock.NewController(t))
	runner.EXPECT().Run(dir, gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_, _ string, _, args []string) (string, error) {
			say, ok := answers[strings.Join(args, " ")]
			if !ok {
				return "", errors.New("git: no answer for " +
					strings.Join(args, " "))
			}
			return say, nil
		}).AnyTimes()
	return repo.At(dir, runner), dir
}

// clean is a git that lists these files, at a commit, clean.
func clean(names ...string) git {
	return git{
		"ls-files -z":             strings.Join(names, "\x00") + "\x00",
		"rev-parse --verify HEAD": head + "\n",
		"rev-parse HEAD^{tree}":   tree + "\n",
		statusWords:               "",
	}
}

// put writes a file under the folder.
func put(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// the walk reads the Go git tracks: its lines, its tests, where it is,
// and the commit and tree, and nothing that go does not build.
func TestWalkReadsTheGoGitTracks(t *testing.T) {
	here, dir := at(t, clean("go.mod", "a/a.go", "a/a_test.go",
		"a/testdata/x.go", ".hidden/h.go", "_skip/s.go", "root.go",
		"README.md"))
	put(t, dir, "a/a.go", "package a\n\nfunc A() {}\n")
	put(t, dir, "a/a_test.go", "package a\n\nimport \"testing\"\n\n"+
		"func TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\n")
	put(t, dir, "a/testdata/x.go", "package x\n")
	put(t, dir, ".hidden/h.go", "package h\n")
	put(t, dir, "_skip/s.go", "package s\n")
	put(t, dir, "root.go", "package root")
	who, sources, err := fingerprint.Walk(here)
	if err != nil {
		t.Fatal(err)
	}
	if who.Commit != head || who.Tree != tree || who.Dirty {
		t.Fatalf("identity %+v", who)
	}
	got := fingerprint.Build(who, sources, nil, nil)
	want := []fingerprint.Package{
		{Path: ".", Counts: fingerprint.Counts{Code: 1}},
		{Path: "a", Counts: fingerprint.Counts{Code: 3, Tests: 6,
			Declared: 2}},
	}
	if len(got.Body.Packages) != len(want) ||
		got.Body.Packages[0] != want[0] || got.Body.Packages[1] != want[1] {
		t.Fatalf("packages %+v", got.Body.Packages)
	}
}

// the anti-test: files that are gone, links and binaries are skipped,
// not counted and not an error.
func TestAntiWalkSkipsWhatIsNotAPlainGoFile(t *testing.T) {
	here, dir := at(t, clean("gone.go", "link.go", "bin.go", "real.go"))
	put(t, dir, "real.go", "package real\n")
	put(t, dir, "bin.go", "package bin\x00\n")
	put(t, dir, "target.go", "package target\n")
	if err := os.Symlink(filepath.Join(dir, "target.go"),
		filepath.Join(dir, "link.go")); err != nil {
		t.Fatal(err)
	}
	_, sources, err := fingerprint.Walk(here)
	if err != nil || len(sources) != 1 || sources[0].Code != 1 {
		t.Fatalf("sources %+v, err %v", sources, err)
	}
}

// a tracked change makes the tree dirty, and the hash says so.
func TestWalkSaysADirtyTree(t *testing.T) {
	answers := clean()
	answers[statusWords] = " M a/a.go\n"
	here, _ := at(t, answers)
	who, _, err := fingerprint.Walk(here)
	if err != nil || !who.Dirty {
		t.Fatalf("%+v, %v", who, err)
	}
}

// the anti-test: every thing git is asked, failing, is an error and
// no fingerprint; so is a test file that does not parse, by name.
func TestAntiWalkRefusesWhatItCannotRead(t *testing.T) {
	for _, drop := range []string{"ls-files -z", "rev-parse --verify HEAD",
		"rev-parse HEAD^{tree}", statusWords} {
		answers := clean("a.go")
		delete(answers, drop)
		here, dir := at(t, answers)
		put(t, dir, "a.go", "package a\n")
		if _, _, err := fingerprint.Walk(here); err == nil {
			t.Errorf("git failing %q was no error", drop)
		}
	}
	here, dir := at(t, clean("a_test.go"))
	put(t, dir, "a_test.go", "package a\nfunc (\n")
	_, _, err := fingerprint.Walk(here)
	if err == nil || !strings.Contains(err.Error(), "a_test.go") {
		t.Fatalf("a test that does not parse: %v", err)
	}
}

// a repository folder that is not there cannot be opened, and a file
// that is there but unreadable is an error naming it.
func TestAntiWalkNeedsTheFolderAndTheFile(t *testing.T) {
	here, dir := at(t, clean("a.go"))
	put(t, dir, "a.go", "package a\n")
	if err := os.Chmod(filepath.Join(dir, "a.go"), 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fingerprint.Walk(here); err == nil {
		t.Fatal("an unreadable file was counted")
	}
	gone, folder := at(t, clean())
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fingerprint.Walk(gone); err == nil {
		t.Fatal("a folder that is not there was walked")
	}
}

// the tests go runs: Test and Fuzz at the top, not a lower case letter
// after, one parameter, no receiver. subtests are not counted.
func TestCountTestsCountsWhatGoRuns(t *testing.T) {
	body := "package a\n\nimport \"testing\"\n\n" +
		"func TestOne(t *testing.T) { t.Run(\"x\", nil) }\n" +
		"func Test(t *testing.T) {}\n" +
		"func TestÜber(t *testing.T) {}\n" +
		"func FuzzIt(f *testing.F) {}\n" +
		"func Testing(t *testing.T) {}\n" +
		"func TestHelper(t *testing.T, more int) {}\n" +
		"func TestHelperValue(t testing.T) {}\n" +
		"func TestWrong(t *testing.F) {}\n" +
		"func TestReturns(t *testing.T) bool { return true }\n" +
		"func (x X) TestMethod(t *testing.T) {}\n" +
		"func BenchmarkIt(b *testing.B) {}\n" +
		"func helper(t *testing.T) {}\n" +
		"func main() {}\n"
	got, err := fingerprint.CountTests([]byte(body))
	if err != nil || got != 4 {
		t.Fatalf("counted %d, err %v; want 4", got, err)
	}
}

// the anti-test: source that does not parse is an error and no count.
func TestAntiCountTestsRefusesBrokenSource(t *testing.T) {
	if got, err := fingerprint.CountTests([]byte("package")); err == nil {
		t.Fatalf("counted %d of broken source", got)
	}
}

// what go test says, read: ok and FAIL lines of the module's packages,
// how long they took as said, and nothing else.
func TestParseResultsReadsGoTestsLines(t *testing.T) {
	said := strings.Join([]string{
		"ok  \texample.com/m/a\t0.215s\tcoverage: 80.0% of statements",
		"ok  \texample.com/m/b\t(cached)\tcoverage: 100.0% of statements",
		"FAIL\texample.com/m/c\t1.5s",
		"ok  \texample.com/m\t0.1s",
		"ok  \texample.com/other/d\t0.1s",
		"ok  \texample.com/mx/e\t0.1s",
		"?   \texample.com/m/f\t[no test files]",
		"--- FAIL: TestX (0.00s)",
		"FAIL",
		"",
	}, "\n")
	got := fingerprint.ParseResults(said, "example.com/m")
	want := []fingerprint.Result{
		{Dir: "a", Passed: true, Took: "0.215s"},
		{Dir: "b", Passed: true, Took: "(cached)"},
		{Dir: "c", Took: "1.5s"},
		{Dir: ".", Passed: true, Took: "0.1s"},
	}
	if len(got) != len(want) {
		t.Fatalf("results %+v", got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Errorf("result %d is %+v, want %+v", index, got[index],
				want[index])
		}
	}
}

// a file the profile names, to its directory under the module.
func TestDirOfFile(t *testing.T) {
	for file, want := range map[string]string{
		"example.com/m/a/b/x.go": "a/b", "example.com/m/x.go": ".",
	} {
		if got, ok := fingerprint.DirOfFile(file, "example.com/m"); !ok ||
			got != want {
			t.Errorf("%s: %q %v, want %q", file, got, ok, want)
		}
	}
}

// the anti-test: a file of another module, or with no folder, is not in
// the module.
func TestAntiDirOfFileRefusesStrangers(t *testing.T) {
	for _, file := range []string{"example.com/other/x.go", "x.go",
		"example.com/mx/x.go"} {
		if got, ok := fingerprint.DirOfFile(file, "example.com/m"); ok {
			t.Errorf("%s is in the module as %q", file, got)
		}
	}
}

// a release's file name is the tag's, and one file's.
func TestFileNameIsTheTagsAndOneFiles(t *testing.T) {
	for tag, want := range map[string]string{
		"v1.2.3": "fingerprint-v1.2.3.txt",
		"rc/v1":  "fingerprint-rc-v1.txt",
		"a\\b":   "fingerprint-a-b.txt",
	} {
		if got := fingerprint.FileName(tag); got != want {
			t.Errorf("%q is %q, want %q", tag, got, want)
		}
	}
}

// write files it where it says, and what is filed verifies.
func TestWriteFilesTheFingerprintUnderMetrics(t *testing.T) {
	here, dir := at(t, clean())
	filed, err := fingerprint.Write(here, made(), "v1.0.0")
	if err != nil || filed != ".game5/metrics/fingerprint-v1.0.0.txt" {
		t.Fatalf("filed %q, err %v", filed, err)
	}
	body, err := os.ReadFile(filepath.Join(dir, filed))
	if err != nil || string(body) != made().Text() {
		t.Fatalf("what was filed: %v\n%s", err, body)
	}
	if err := fingerprint.Verify(string(body)); err != nil {
		t.Fatal(err)
	}
}

// the anti-test: a folder that cannot be made, a name that is a folder
// and a repository that is not there are errors, and nothing escapes.
func TestAntiWriteRefusesWhatItCannotFile(t *testing.T) {
	blocked, dir := at(t, clean())
	put(t, dir, ".game5", "a file where the folder goes")
	if _, err := fingerprint.Write(blocked, made(), "v1"); err == nil {
		t.Fatal("filed under a file")
	}
	taken, dir := at(t, clean())
	name := filepath.Join(dir, fingerprint.Folder, fingerprint.FileName("v1"))
	if err := os.MkdirAll(name, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := fingerprint.Write(taken, made(), "v1"); err == nil {
		t.Fatal("filed over a folder")
	}
	gone, folder := at(t, clean())
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if _, err := fingerprint.Write(gone, made(), "v1"); err == nil {
		t.Fatal("filed in a folder that is not there")
	}
	escape, dir := at(t, clean())
	if _, err := fingerprint.Write(escape, made(), "../../x"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "x.txt")); err == nil {
		t.Fatal("a tag with dots left the repository")
	}
}

func TestHarnessIsNotATestDeclaration(t *testing.T) {
	for _, tc := range []struct {
		param string
		want  int
	}{
		{"*testing.M", 0}, {"*M", 0}, {"*testing.T", 1}, {"*T", 1},
	} {
		n, err := fingerprint.CountTests([]byte("package p\nfunc TestMain(m " + tc.param + ") {}\n"))
		if err != nil || n != tc.want {
			t.Errorf("TestMain(%s) count = %d, %v", tc.param, n, err)
		}
	}
}
