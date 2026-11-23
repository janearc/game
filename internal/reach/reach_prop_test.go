package reach_test

import (
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/reach"
)

// the words drawn from: functions, test files and tests.
var (
	drawnFunctions = []string{"a.go:F", "a.go:G", "a.go:H", "b.go:I"}
	drawnFiles     = []string{"a_test.go", "b_test.go"}
	drawnTests     = []string{"TestA", "TestB", "TestC", "TestD"}
)

// subset is some of the words, in their order.
func subset(t *rapid.T, words []string, label string) []string {
	var got []string
	for _, word := range words {
		if rapid.Bool().Draw(t, label+" "+word) {
			got = append(got, word)
		}
	}
	return got
}

// drawCoverage is evidence of some of the tests, each in a file, each
// reaching some functions, a few reaching everything.
func drawCoverage(t *rapid.T) (reach.Coverage, map[string]string) {
	cov := reach.Coverage{Measured: subset(t, drawnFunctions,
		"measured")}
	tests := map[string]string{}
	for _, name := range drawnTests {
		file := rapid.SampledFrom(drawnFiles).Draw(t, name+" file")
		tests[name] = file
		if !rapid.Bool().Draw(t, name+" collected") {
			continue
		}
		cov.Tests = append(cov.Tests, reach.Test{Name: name, File: file,
			Seconds:    float64(rapid.IntRange(0, 9).Draw(t, "s")),
			Everything: rapid.Bool().Draw(t, name+" everything"),
			Reached:    subset(t, drawnFunctions, name+" reached")})
	}
	return cov, tests
}

// drawChanges is a change set, and one with more in it.
func drawChanges(t *rapid.T) (fewer, more reach.Changes) {
	more = reach.Changes{
		Functions: subset(t, drawnFunctions, "functions"),
		TestFiles: subset(t, drawnFiles, "test files"),
		NewTests:  subset(t, drawnTests, "new tests"),
	}
	if rapid.Bool().Draw(t, "everything") {
		more.Everything = []string{"a.go: outside its functions changed"}
	}
	fewer = reach.Changes{
		Functions: subset(t, more.Functions, "fewer functions"),
		TestFiles: subset(t, more.TestFiles, "fewer test files"),
		NewTests:  subset(t, more.NewTests, "fewer new tests"),
	}
	if rapid.Bool().Draw(t, "fewer everything") {
		fewer.Everything = more.Everything
	}
	return fewer, more
}

// changing more never reaches fewer tests.
func TestReachedIsMonotone(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cov, tests := drawCoverage(t)
		fewer, more := drawChanges(t)
		small := reach.Reach(cov, fewer, tests).Reached
		large := reach.Reach(cov, more, tests).Reached
		for _, name := range small {
			if !slices.Contains(large, name) {
				t.Fatalf("%s reached by %+v and not by %+v", name,
					fewer, more)
			}
		}
	})
}

// a change set of nothing reaches nothing, whatever the evidence.
func TestNothingReachesNothing(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cov, tests := drawCoverage(t)
		got := reach.Reach(cov, reach.Changes{}, tests)
		if got.Reached != nil || got.Why != nil {
			t.Fatalf("nothing reached %v, why %v", got.Reached, got.Why)
		}
	})
}

// the anti-test of both: a change set of something reaches a test
// that reached what changed.
func TestAntiSomethingReachesItsTest(t *testing.T) {
	t.Parallel()
	cov := reach.Coverage{Measured: drawnFunctions, Tests: []reach.Test{
		{Name: "TestA", File: "a_test.go",
			Reached: drawnFunctions[:count.One]}}}
	got := reach.Reach(cov, reach.Changes{
		Functions: drawnFunctions[:count.One]},
		map[string]string{"TestA": "a_test.go"})
	if !slices.Equal(got.Reached, []string{"TestA"}) {
		t.Errorf("reached %v", got.Reached)
	}
}

// a changed function that was measured and that no collected test
// reached reaches every test, and the reason names it.
func TestAnUnreachedChangedFunctionReachesEveryTest(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cov, tests := drawCoverage(t)
		fn := rapid.SampledFrom(drawnFunctions).Draw(t, "function")
		cov.Measured = append(cov.Measured, fn)
		for i := range cov.Tests {
			cov.Tests[i].Reached = slices.DeleteFunc(
				slices.Clone(cov.Tests[i].Reached),
				func(have string) bool { return have == fn })
		}
		got := reach.Reach(cov, reach.Changes{Functions: []string{fn}},
			tests)
		if len(got.Reached) != len(tests) {
			t.Fatalf("%s reached %v of %d tests", fn, got.Reached,
				len(tests))
		}
		if !slices.ContainsFunc(got.Why, func(why string) bool {
			return strings.HasPrefix(why, fn+" changed and no ")
		}) {
			t.Fatalf("why %v does not name %s", got.Why, fn)
		}
	})
}
