package reach_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/reach"
)

// evidenceKey is the key the evidence was collected at.
func evidenceKey() keys.Key {
	return keys.Key{Package: "example.com/m/a", Sum: "ab",
		Inputs: []keys.Input{
			{Kind: keys.GoVersion, Name: "go", Digest: "v1"},
			{Kind: keys.Source, Name: "a/a.go", Digest: "s1"},
			{Kind: keys.Source, Name: "a/a.c", Digest: "c1"},
			{Kind: keys.Testdata, Name: "a/testdata/x", Digest: "d1"},
		}}
}

// evidenceSource is the source as it was collected: F and G in a.go,
// TestF and TestG in a_test.go, TestBoth in b_test.go.
func evidenceSource() reach.Source {
	return reach.Source{Key: evidenceKey(), Hashes: reach.Hashes{
		Functions: map[string]string{"a/a.go:F": "f1",
			"a/a.go:G": "g1"},
		Files: map[string]string{"a/a.go": "o1"},
		TestFiles: map[string]string{"a/a_test.go": "t1",
			"a/b_test.go": "u1"},
		TestOutside: map[string]string{"a/a_test.go": "x1",
			"a/b_test.go": "y1"},
		Tests: map[string]string{"TestF": "a/a_test.go",
			"TestG": "a/a_test.go", "TestBoth": "a/b_test.go"},
	}}
}

// evidenceCoverage is what each test reached: TestF F, TestG G, and
// TestBoth both, at 1, 2 and 4 seconds.
func evidenceCoverage() reach.Coverage {
	return reach.Coverage{Package: "example.com/m/a", Sum: "ab",
		Tests: []reach.Test{
			{Name: "TestF", File: "a/a_test.go", Seconds: 1,
				Passed: true, Reached: []string{"a/a.go:F"}},
			{Name: "TestG", File: "a/a_test.go", Seconds: 2,
				Passed: true, Reached: []string{"a/a.go:G"}},
			{Name: "TestBoth", File: "a/b_test.go", Seconds: 4,
				Passed:  true,
				Reached: []string{"a/a.go:F", "a/a.go:G"}},
		},
		Measured: []string{"a/a.go:F", "a/a.go:G"},
	}
}

// now is the source as it is now: the evidence's, changed by edit.
func now(edit func(*reach.Source)) reach.Source {
	src := evidenceSource()
	src.Key.Inputs = slices.Clone(src.Key.Inputs)
	for _, hashes := range []*map[string]string{&src.Hashes.Functions,
		&src.Hashes.Files, &src.Hashes.TestFiles,
		&src.Hashes.TestOutside, &src.Hashes.Tests} {
		*hashes = maps.Clone(*hashes)
	}
	edit(&src)
	return src
}

// answered is the answer for the source edited, against the evidence.
func answered(edit func(*reach.Source)) reach.Answer {
	after := now(edit)
	changes := reach.Diff(evidenceSource(), after)
	return reach.Reach(evidenceCoverage(), changes, after.Hashes.Tests)
}

// all is every test, sorted.
var all = []string{"TestBoth", "TestF", "TestG"}

// reachedAre fails the test unless exactly these tests are reached and
// not every one for a reason.
func reachedAre(t *testing.T, got reach.Answer, want ...string) {
	t.Helper()
	if !slices.Equal(got.Reached, want) || got.Why != nil {
		t.Errorf("reached %v (why %v), want %v", got.Reached, got.Why,
			want)
	}
}

// everything fails the test unless every test is reached, for a reason
// that says what.
func everything(t *testing.T, got reach.Answer, says string) {
	t.Helper()
	why := strings.Join(got.Why, "; ")
	if !slices.Equal(got.Reached, all) || !strings.Contains(why, says) {
		t.Errorf("reached %v, why %q; want all, for %q", got.Reached,
			why, says)
	}
}

func TestNothingChangedReachesNothing(t *testing.T) {
	t.Parallel()
	got := answered(func(*reach.Source) {})
	reachedAre(t, got)
	if !slices.Equal(got.Tests, all) || got.Of != 7 {
		t.Errorf("tests %v of %v s", got.Tests, got.Of)
	}
}

// a changed function reaches the tests that reached it, and costs what
// they cost.
func TestAChangedFunctionReachesItsTests(t *testing.T) {
	t.Parallel()
	got := answered(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:F"] = "f2"
	})
	reachedAre(t, got, "TestBoth", "TestF")
	if got.Seconds != 5 || got.Unknown != count.Nothing {
		t.Errorf("cost %v s, %d unknown", got.Seconds, got.Unknown)
	}
}

func TestAntiTheOtherFunctionReachesTheOtherTests(t *testing.T) {
	t.Parallel()
	got := answered(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:G"] = "g2"
	})
	reachedAre(t, got, "TestBoth", "TestG")
}

func TestARemovedFunctionReachesItsTests(t *testing.T) {
	t.Parallel()
	got := answered(func(src *reach.Source) {
		delete(src.Hashes.Functions, "a/a.go:F")
	})
	reachedAre(t, got, "TestBoth", "TestF")
}

// a changed test file reaches the tests in it.
func TestAChangedTestFileReachesItsTests(t *testing.T) {
	t.Parallel()
	got := answered(func(src *reach.Source) {
		src.Hashes.TestFiles["a/a_test.go"] = "t2"
	})
	reachedAre(t, got, "TestF", "TestG")
}

func TestAntiTheOtherTestFileReachesItsTest(t *testing.T) {
	t.Parallel()
	got := answered(func(src *reach.Source) {
		src.Hashes.TestFiles["a/b_test.go"] = "u2"
	})
	reachedAre(t, got, "TestBoth")
}

// a test moved to a file that changed is reached by the file it is in
// now.
func TestATestMovedIsReachedByItsNewFile(t *testing.T) {
	t.Parallel()
	got := answered(func(src *reach.Source) {
		src.Hashes.Tests["TestBoth"] = "a/a_test.go"
		src.Hashes.TestFiles["a/a_test.go"] = "t2"
	})
	reachedAre(t, got, "TestBoth", "TestF", "TestG")
}

// a new test is reached, at a cost not known.
func TestANewTestIsReached(t *testing.T) {
	t.Parallel()
	got := answered(func(src *reach.Source) {
		src.Hashes.Tests["TestNew"] = "a/b_test.go"
		src.Hashes.TestFiles["a/b_test.go"] = "u2"
	})
	reachedAre(t, got, "TestBoth", "TestNew")
	if got.Unknown != count.One || got.Seconds != 4 {
		t.Errorf("%d unknown, %v s", got.Unknown, got.Seconds)
	}
}

// a new test in a test file that did not change is still new, and the
// only change: it is named, it counts as a change, and it is reached.
func TestANewTestAloneIsReached(t *testing.T) {
	t.Parallel()
	edit := func(src *reach.Source) {
		src.Hashes.Tests["TestNew"] = "a/a_test.go"
	}
	changes := reach.Diff(evidenceSource(), now(edit))
	if !slices.Equal(changes.NewTests, []string{"TestNew"}) ||
		changes.None() {
		t.Errorf("changes %+v", changes)
	}
	got := answered(edit)
	reachedAre(t, got, "TestNew")
	if got.Unknown != count.One || got.Seconds != 0 {
		t.Errorf("%d unknown, %v s", got.Unknown, got.Seconds)
	}
}

func TestAntiAnOldTestIsNotNew(t *testing.T) {
	t.Parallel()
	changes := reach.Diff(evidenceSource(), now(func(*reach.Source) {}))
	if changes.NewTests != nil {
		t.Errorf("new tests %v", changes.NewTests)
	}
}

// a test that reached everything is reached by any change, and by no
// change is not.
func TestATestThatReachedEverythingIsReachedByAnyChange(t *testing.T) {
	t.Parallel()
	cov := evidenceCoverage()
	cov.Tests[count.First].Everything = true
	src := now(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:G"] = "g2"
	})
	got := reach.Reach(cov, reach.Diff(evidenceSource(), src),
		src.Hashes.Tests)
	reachedAre(t, got, "TestBoth", "TestF", "TestG")
	got = reach.Reach(cov, reach.Diff(evidenceSource(), evidenceSource()),
		src.Hashes.Tests)
	reachedAre(t, got)
}

// the conservative cases: each reaches everything and says why.
func TestAFileOutsideItsFunctionsReachesEverything(t *testing.T) {
	t.Parallel()
	everything(t, answered(func(src *reach.Source) {
		src.Hashes.Files["a/a.go"] = "o2"
	}), "a/a.go: outside its functions changed")
}

func TestANewFileReachesEverything(t *testing.T) {
	t.Parallel()
	everything(t, answered(func(src *reach.Source) {
		src.Hashes.Files["a/b.go"] = "o3"
	}), "a/b.go: new")
}

func TestAGoneFileReachesEverything(t *testing.T) {
	t.Parallel()
	everything(t, answered(func(src *reach.Source) {
		delete(src.Hashes.Files, "a/a.go")
	}), "a/a.go: gone")
}

func TestATestHelperReachesEverything(t *testing.T) {
	t.Parallel()
	everything(t, answered(func(src *reach.Source) {
		src.Hashes.TestOutside["a/b_test.go"] = "y2"
	}), "a/b_test.go: outside its tests changed")
}

func TestANewFunctionReachesEverything(t *testing.T) {
	t.Parallel()
	everything(t, answered(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:H"] = "h1"
	}), "a/a.go:H is new")
}

func TestAFunctionNotMeasuredReachesEverything(t *testing.T) {
	t.Parallel()
	after := now(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:F"] = "f2"
	})
	cov := evidenceCoverage()
	cov.Measured = []string{"a/a.go:G"}
	got := reach.Reach(cov, reach.Diff(evidenceSource(), after),
		after.Hashes.Tests)
	everything(t, got, "a/a.go:F was not measured")
}

// an input of the key that is not go source reaches everything; a go
// file's input moving alone, as a comment does, reaches nothing.
func TestAnInputThatIsNotGoReachesEverything(t *testing.T) {
	t.Parallel()
	for at, says := range map[int]string{
		0: "GoVersion go moved", 2: "Source a/a.c moved",
		3: "Testdata a/testdata/x moved",
	} {
		everything(t, answered(func(src *reach.Source) {
			src.Key.Inputs[at].Digest = "moved"
		}), says)
	}
}

func TestAntiAGoSourceInputMovingAloneReachesNothing(t *testing.T) {
	t.Parallel()
	reachedAre(t, answered(func(src *reach.Source) {
		src.Key.Inputs[count.One].Digest = "s2"
	}))
}

func TestAnInputAddedReachesEverything(t *testing.T) {
	t.Parallel()
	everything(t, answered(func(src *reach.Source) {
		src.Key.Inputs = append(src.Key.Inputs, keys.Input{
			Kind: keys.Environ, Name: "CI", Digest: "e"})
	}), "Environ CI moved")
}

func TestPattern(t *testing.T) {
	t.Parallel()
	got := reach.Pattern([]string{"TestA", "TestB"})
	if got != "^(TestA|TestB)$" {
		t.Errorf("pattern %q", got)
	}
}

// a changed function that was measured and that no collected test
// reached is not known to be unreached: an example or a fuzz seed may
// cover it, and the collection runs neither.
func TestAFunctionNoTestReachedReachesEverything(t *testing.T) {
	t.Parallel()
	after := now(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:F"] = "f2"
	})
	cov := evidenceCoverage()
	for i := range cov.Tests {
		cov.Tests[i].Reached = []string{"a/a.go:G"}
	}
	got := reach.Reach(cov, reach.Diff(evidenceSource(), after),
		after.Hashes.Tests)
	everything(t, got, "a/a.go:F changed and no measured test reaches "+
		"it; an example or a fuzz seed may")
}

func TestAntiOneTestReachingItNamesJustThatTest(t *testing.T) {
	t.Parallel()
	after := now(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:F"] = "f2"
	})
	cov := evidenceCoverage()
	for i := range cov.Tests {
		cov.Tests[i].Reached = []string{"a/a.go:G"}
	}
	cov.Tests[1].Reached = []string{"a/a.go:F"}
	got := reach.Reach(cov, reach.Diff(evidenceSource(), after),
		after.Hashes.Tests)
	reachedAre(t, got, "TestG")
}

// the function a test reached is the one that changed, not another:
// G is reached, F changed, so F is the one named.
func TestAntiAnUnreachedFunctionUnchangedSaysNothing(t *testing.T) {
	t.Parallel()
	after := now(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:G"] = "g2"
	})
	cov := evidenceCoverage()
	for i := range cov.Tests {
		cov.Tests[i].Reached = []string{"a/a.go:G"}
	}
	got := reach.Reach(cov, reach.Diff(evidenceSource(), after),
		after.Hashes.Tests)
	if got.Why != nil {
		t.Errorf("why %v for a function a test reached", got.Why)
	}
}

// withLeft is the evidence's coverage with these names left out of the
// collection.
func withLeft(left ...string) reach.Coverage {
	cov := evidenceCoverage()
	cov.Left = left
	return cov
}

// the examples and fuzz targets the collection left out are named by
// Unmeasured, sorted; benchmarks and names that are not theirs are not.
func TestUnmeasuredNamesExamplesAndFuzzTargets(t *testing.T) {
	t.Parallel()
	got := reach.Unmeasured(withLeft("FuzzZ", "BenchmarkX", "ExampleY",
		"Example", "Examples", "Fuzzy", "Example_a"))
	want := []string{"Example", "ExampleY", "Example_a", "FuzzZ"}
	if !slices.Equal(got, want) {
		t.Errorf("unmeasured %v, want %v", got, want)
	}
}

// the anti-test: with nothing left out, nothing is unmeasured.
func TestAntiNothingLeftOutIsNothingUnmeasured(t *testing.T) {
	t.Parallel()
	if got := reach.Unmeasured(withLeft()); got != nil {
		t.Errorf("unmeasured %v of nothing", got)
	}
	if got := reach.Unmeasured(withLeft("BenchmarkX")); got != nil {
		t.Errorf("unmeasured %v of a benchmark", got)
	}
}

// when any test is reached, every example and fuzz target is reached
// with it, by name; F changed, ExampleF may call it.
func TestAnythingReachedReachesTheExamplesAndFuzzTargets(t *testing.T) {
	t.Parallel()
	after := now(func(src *reach.Source) {
		src.Hashes.Functions["a/a.go:F"] = "f2"
	})
	cov := withLeft("BenchmarkX", "FuzzZ", "ExampleF")
	got := reach.Reach(cov, reach.Diff(evidenceSource(), after),
		after.Hashes.Tests)
	reachedAre(t, got, "TestBoth", "TestF")
	if !slices.Equal(got.Unmeasured, []string{"ExampleF", "FuzzZ"}) {
		t.Errorf("unmeasured %v", got.Unmeasured)
	}
	run := []string{"TestBoth", "TestF", "ExampleF", "FuzzZ"}
	if !slices.Equal(got.Run(), run) ||
		reach.Pattern(got.Run()) != "^(TestBoth|TestF|ExampleF|FuzzZ)$" {
		t.Errorf("run %v", got.Run())
	}
}

// the anti-test: when nothing is reached, no example or fuzz target is.
func TestAntiNothingReachedReachesNoExample(t *testing.T) {
	t.Parallel()
	got := reach.Reach(withLeft("ExampleF", "FuzzZ"), reach.Changes{},
		evidenceSource().Hashes.Tests)
	if got.Unmeasured != nil || got.Run() != nil {
		t.Errorf("unmeasured %v, run %v", got.Unmeasured, got.Run())
	}
	cov := withLeft("ExampleF")
	cov.Tests = nil
	cov.Measured = nil
	none := reach.Reach(cov, reach.Changes{Functions: []string{"x"}},
		map[string]string{})
	if none.Unmeasured != nil {
		t.Errorf("unmeasured %v with no test to reach", none.Unmeasured)
	}
}

// every test reached for a reason reaches every example too.
func TestEverythingReachedReachesTheExamplesToo(t *testing.T) {
	t.Parallel()
	after := now(func(src *reach.Source) {
		src.Hashes.Files["a/a.go"] = "o2"
	})
	cov := withLeft("ExampleF")
	got := reach.Reach(cov, reach.Diff(evidenceSource(), after),
		after.Hashes.Tests)
	everything(t, got, "outside its functions")
	if !slices.Equal(got.Unmeasured, []string{"ExampleF"}) {
		t.Errorf("unmeasured %v", got.Unmeasured)
	}
}
