package reach_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/reach"
)

// module is the module the collected repositories are.
const module = "example.com/m"

// collectedCode is the package collected: two functions.
const collectedCode = `package a

func F() int {
	return 1
}

func G() int {
	return 2
}
`

// collectedTests is its tests.
const collectedTests = `package a

import "testing"

func TestF(t *testing.T) { F() }

func TestG(t *testing.T) { G() }

func TestBoth(t *testing.T) { F(); G() }
`

// collected is a repository holding the package, and its plan.
func collected(t *testing.T) reach.Plan {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"a/a.go": collectedCode, "a/a_test.go": collectedTests,
	} {
		at := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	key := keyOf("a/a.go", "a/a_test.go")
	return reach.Plan{Root: root, Dir: dir, Module: module, Key: key,
		Workers: 2, Timeout: time.Minute, Clock: ticking()}
}

// ticking is a clock a second further on at each reading.
func ticking() func() time.Time {
	var mutex sync.Mutex
	now := time.Unix(1000, 0).UTC()
	return func() time.Time {
		mutex.Lock()
		defer mutex.Unlock()
		now = now.Add(time.Second)
		return now
	}
}

// having is a matcher of a call's words that holds a word starting so;
// gomock asks it of the first word alone too, and that is no match.
func having(start string) gomock.Matcher {
	return gomock.Cond(func(words any) bool {
		list, ok := words.([]string)
		return ok && slices.ContainsFunc(list, func(w string) bool {
			return strings.HasPrefix(w, start)
		})
	})
}

// valueOf is the value of a flag among words, flag=value.
func valueOf(words []string, flag string) string {
	for _, word := range words {
		if value, ok := strings.CutPrefix(word, flag+"="); ok {
			return value
		}
	}
	return ""
}

// profiles answers a test's run: the profile it writes, by test, or
// the error it fails with.
type profiles struct {
	write map[string]string
	fail  map[string]error
	// late is the error a test fails with after it has written its
	// profile.
	late map[string]error
	// plain is what go test -json prints of the package run whole.
	plain string
}

// run is a test binary's run, as the mock is told to answer it.
func (said profiles) run(_, _ string, words ...string) (string, error) {
	name := strings.Trim(valueOf(words, "-test.run"), "^$")
	if err := said.fail[name]; err != nil {
		return "", err
	}
	text, ok := said.write[name]
	if !ok {
		return "", said.late[name]
	}
	err := os.WriteFile(valueOf(words, "-test.coverprofile"),
		[]byte(text), 0o644)
	if err != nil {
		return "", err
	}
	return "", said.late[name]
}

// expect tells the mock what go and the binary answer: the build, the
// listing, and each test's run.
func expect(t *testing.T, plan reach.Plan, listing string,
	said profiles) *MockRunner {
	t.Helper()
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(plan.Dir, "go", having("-coverpkg")).Return("", nil)
	pkgDir := filepath.Join(plan.Dir, "a")
	mock.EXPECT().Run(pkgDir, gomock.Any(), having("-test.list")).
		Return(listing, nil)
	mock.EXPECT().Run(pkgDir, "env", having("-test.run")).
		DoAndReturn(said.run).AnyTimes()
	mock.EXPECT().Run(plan.Dir, "go", having("GOROOT")).
		Return(goroot+"\n", nil)
	mock.EXPECT().Run(plan.Dir, "go", having("-json")).
		Return(said.plain, nil)
	return mock
}

// goroot is where go says its toolchain is.
const goroot = "/tc/go"

// a profile line of a/a.go of the package collected.
const (
	blockF = "example.com/m/a/a.go:3.14,5.2 1 "
	blockG = "example.com/m/a/a.go:7.14,9.2 1 "
)

// each test is filed with what it reached; a test that failed, wrote no
// profile, or is in no test file read, reaches everything; what is not
// a test is left out and said.
func TestCollectFilesWhatEachTestReached(t *testing.T) {
	t.Parallel()
	plan := collected(t)
	mock := expect(t, plan, "TestF\nTestG\nTestBoth\nTestElsewhere\n"+
		"BenchmarkX\nExampleY\nFuzzZ\n", profiles{
		write: map[string]string{
			"TestF":         coverProfile(blockF+"1", blockG+"0"),
			"TestBoth":      coverProfile(blockF+"1", blockG+"1"),
			"TestElsewhere": coverProfile(blockF+"1", blockG+"0"),
		},
		fail: map[string]error{"TestG": errors.New("exit status 1")},
	})
	cov, src, err := reach.Collect(mock, plan)
	if err != nil {
		t.Fatal(err)
	}
	want := []reach.Test{
		{Name: "TestF", File: "a/a_test.go", Passed: true,
			Reached: []string{"a/a.go:F"}},
		{Name: "TestG", File: "a/a_test.go", Everything: true},
		{Name: "TestBoth", File: "a/a_test.go", Passed: true,
			Reached: []string{"a/a.go:F", "a/a.go:G"}},
		{Name: "TestElsewhere", Passed: true, Everything: true},
	}
	for at, test := range cov.Tests {
		test.Seconds = count.Nothing
		if !testsEqual(test, want[at]) {
			t.Errorf("test %d: %+v, want %+v", at, test, want[at])
		}
	}
	if !slices.Equal(cov.Left, []string{"BenchmarkX", "ExampleY",
		"FuzzZ"}) || !slices.Equal(cov.Measured,
		[]string{"a/a.go:F", "a/a.go:G"}) {
		t.Errorf("left %v, measured %v", cov.Left, cov.Measured)
	}
	if cov.Package != plan.Key.Package || cov.Sum != plan.Key.Sum ||
		!cov.When.After(time.Unix(1000, 0)) || cov.Seconds <= 0 {
		t.Errorf("collection %s %s at %v for %v s", cov.Package,
			cov.Sum, cov.When, cov.Seconds)
	}
	if src.Key.Sum != plan.Key.Sum || len(src.Hashes.Functions) != 2 {
		t.Errorf("source %+v", src)
	}
	if _, err := os.Stat(filepath.Join(plan.Dir, "bin", ".reach",
		plan.Key.Sum)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the work folder was left: %v", err)
	}
}

// testsEqual is whether two tests are the same, seconds and all.
func testsEqual(one, other reach.Test) bool {
	return one.Name == other.Name && one.File == other.File &&
		one.Passed == other.Passed && one.Everything == other.Everything &&
		slices.Equal(one.Reached, other.Reached)
}

// a test that failed reaches everything, whatever its profile says: a
// good profile of a failed run is no answer.
func TestATestThatFailedAfterItsProfileReachesEverything(t *testing.T) {
	t.Parallel()
	plan := collected(t)
	mock := expect(t, plan, "TestF\nTestG\nTestBoth\n", profiles{
		write: map[string]string{
			"TestF":    coverProfile(blockF+"1", blockG+"0"),
			"TestG":    coverProfile(blockF+"0", blockG+"1"),
			"TestBoth": coverProfile(blockF+"1", blockG+"1"),
		},
		late: map[string]error{"TestF": errors.New("exit status 1")},
	})
	cov, _, err := reach.Collect(mock, plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range cov.Tests {
		failed := test.Name == "TestF"
		if test.Everything != failed || test.Passed == failed ||
			(failed && test.Reached != nil) {
			t.Errorf("%s: everything %v, passed %v, reached %v",
				test.Name, test.Everything, test.Passed, test.Reached)
		}
	}
}

// a profile that is not one, or names a file not read, reaches
// everything.
func TestAProfileThatDoesNotAnswerReachesEverything(t *testing.T) {
	t.Parallel()
	plan := collected(t)
	mock := expect(t, plan, "TestF\nTestG\nTestBoth\n", profiles{
		write: map[string]string{
			"TestF":    "not a profile",
			"TestG":    coverProfile("example.com/m/b/b.go:1.1,2.2 1 1"),
			"TestBoth": coverProfile(blockF + "1"),
		},
	})
	cov, _, err := reach.Collect(mock, plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range cov.Tests {
		if test.Everything != (test.Name != "TestBoth") {
			t.Errorf("%s: everything is %v", test.Name, test.Everything)
		}
	}
}

// variables are set by env for the build, the list and the runs, and
// the flags are given to the build; with none, go is run as itself.
func TestCollectSetsTheVariablesAndFlags(t *testing.T) {
	t.Parallel()
	plan := collected(t)
	plan.Env = []string{"RAPID_CHECKS=3"}
	plan.Flags = []string{"-ldflags=-X=x.y=3"}
	plan.Workers = count.Nothing
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(plan.Dir, "env", gomock.Any()).DoAndReturn(
		func(_, _ string, words ...string) (string, error) {
			if words[len(words)-count.One] == "GOROOT" {
				return goroot, nil
			}
			if words[count.First] != "RAPID_CHECKS=3" ||
				!slices.Contains(words, "-ldflags=-X=x.y=3") ||
				words[len(words)-count.One] != "./a" {
				t.Errorf("build words %v", words)
			}
			return "", nil
		}).Times(3)
	pkgDir := filepath.Join(plan.Dir, "a")
	mock.EXPECT().Run(pkgDir, "env", having("-test.list")).
		Return("TestF\n", nil)
	mock.EXPECT().Run(pkgDir, "env", having("-test.run")).DoAndReturn(
		func(_, _ string, words ...string) (string, error) {
			if !strings.HasPrefix(words[count.First], "GOCOVERDIR=") ||
				words[count.One] != "RAPID_CHECKS=3" {
				t.Errorf("run words %v", words)
			}
			return "", nil
		})
	if _, _, err := reach.Collect(mock, plan); err != nil {
		t.Fatal(err)
	}
}

// a build or a listing that fails is the error, and nothing is given.
func TestABuildOrListThatFailsIsTheError(t *testing.T) {
	t.Parallel()
	broke := errors.New("broke")
	for _, failing := range []string{"build", "list"} {
		plan := collected(t)
		mock := NewMockRunner(gomock.NewController(t))
		build := mock.EXPECT().Run(plan.Dir, "go", gomock.Any())
		if failing == "build" {
			build.Return("", broke)
		} else {
			build.Return("", nil)
			mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any()).
				Return("", broke)
		}
		_, _, err := reach.Collect(mock, plan)
		if !errors.Is(err, broke) ||
			!strings.Contains(err.Error(), failing) {
			t.Errorf("%s: %v", failing, err)
		}
	}
}

// source that cannot be read, or a work folder that cannot be made,
// is the error, and nothing runs.
func TestCollectRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	plan := collected(t)
	plan.Key.Inputs = append(plan.Key.Inputs,
		keys.Input{Kind: keys.Source, Name: "a/gone.go"})
	mock := NewMockRunner(gomock.NewController(t))
	if _, _, err := reach.Collect(mock, plan); err == nil {
		t.Error("a missing source was collected")
	}
	plan = collected(t)
	err := os.WriteFile(filepath.Join(plan.Dir, "bin"), nil, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reach.Collect(mock, plan); err == nil {
		t.Error("a work folder under a file was made")
	}
}

// coverProfile is a profile in set mode of the lines given.
func coverProfile(lines ...string) string {
	return "mode: set\n" + strings.Join(lines, "\n") + "\n"
}

// a test is run with the go the build ran under first on PATH, and
// GOROOT of it, after the variables of the plan.
func TestCollectGivesEachTestTheGoItWasBuiltBy(t *testing.T) {
	t.Parallel()
	plan := collected(t)
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(plan.Dir, "go", having("-coverpkg")).Return("", nil)
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), having("-test.list")).
		Return("TestF\n", nil)
	mock.EXPECT().Run(plan.Dir, "go", having("GOROOT")).Return(goroot, nil)
	mock.EXPECT().Run(plan.Dir, "go", having("-json")).Return("", nil)
	var seen []string
	mock.EXPECT().Run(filepath.Join(plan.Dir, "a"), "env",
		having("-test.run")).DoAndReturn(
		func(_, _ string, words ...string) (string, error) {
			seen = words
			return "", nil
		})
	if _, _, err := reach.Collect(mock, plan); err != nil {
		t.Fatal(err)
	}
	path := "PATH=" + goroot + "/bin" + string(filepath.ListSeparator)
	if !slices.Contains(seen, "GOROOT="+goroot) ||
		!slices.ContainsFunc(seen, func(w string) bool {
			return strings.HasPrefix(w, path)
		}) {
		t.Errorf("run words %v", seen)
	}
}

// anti: with no answer from go, a test is given no GOROOT and no PATH.
func TestAntiNoToolchainAnswerGivesTheTestNothing(t *testing.T) {
	t.Parallel()
	for _, answer := range []struct {
		said string
		err  error
	}{{"", nil}, {goroot, errors.New("no go")}} {
		plan := collected(t)
		mock := NewMockRunner(gomock.NewController(t))
		mock.EXPECT().Run(plan.Dir, "go", having("-coverpkg")).
			Return("", nil)
		mock.EXPECT().Run(gomock.Any(), gomock.Any(), having("-test.list")).
			Return("TestF\n", nil)
		mock.EXPECT().Run(plan.Dir, "go", having("GOROOT")).
			Return(answer.said, answer.err)
		mock.EXPECT().Run(plan.Dir, "go", having("-json")).Return("", nil)
		mock.EXPECT().Run(gomock.Any(), "env", having("-test.run")).
			DoAndReturn(func(_, _ string, words ...string) (string,
				error) {
				for _, word := range words {
					if strings.HasPrefix(word, "GOROOT=") ||
						strings.HasPrefix(word, "PATH=") {
						t.Errorf("a test was given %s", word)
					}
				}
				return "", nil
			})
		if _, _, err := reach.Collect(mock, plan); err != nil {
			t.Fatal(err)
		}
	}
}
