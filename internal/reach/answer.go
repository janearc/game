package reach

import (
	"maps"
	"slices"
	"strings"

	"github.com/janearc/game/internal/count"
)

// Diff is what moved from the evidence, was, to now.
func Diff(was, now Source) Changes {
	var changes Changes
	for _, in := range now.Key.Moved(was.Key) {
		if !goSource(in) {
			changes.Everything = append(changes.Everything,
				in.String()+" moved")
		}
	}
	changes.Everything = append(changes.Everything,
		moved(was.Hashes.Files, now.Hashes.Files,
			"outside its functions")...)
	changes.Everything = append(changes.Everything,
		moved(was.Hashes.TestOutside, now.Hashes.TestOutside,
			"outside its tests")...)
	for name, sum := range was.Hashes.Functions {
		if now.Hashes.Functions[name] != sum {
			changes.Functions = append(changes.Functions, name)
		}
	}
	for name := range now.Hashes.Functions {
		if _, ok := was.Hashes.Functions[name]; !ok {
			changes.New = append(changes.New, name)
			changes.Everything = append(changes.Everything,
				name+" is new")
		}
	}
	for name, sum := range was.Hashes.TestFiles {
		if now.Hashes.TestFiles[name] != sum {
			changes.TestFiles = append(changes.TestFiles, name)
		}
	}
	for name := range now.Hashes.Tests {
		if _, ok := was.Hashes.Tests[name]; !ok {
			changes.NewTests = append(changes.NewTests, name)
		}
	}
	return changes.sorted()
}

// moved is a reason for each file whose hash differs, is new or is
// gone, as how: "file: how changed".
func moved(was, now map[string]string, how string) []string {
	var got []string
	for name, sum := range was {
		if after, ok := now[name]; !ok {
			got = append(got, name+": gone")
		} else if after != sum {
			got = append(got, name+": "+how+" changed")
		}
	}
	for name := range now {
		if _, ok := was[name]; !ok {
			got = append(got, name+": new")
		}
	}
	return got
}

// sorted is the changes with each list sorted.
func (changes Changes) sorted() Changes {
	for _, list := range [][]string{changes.Everything,
		changes.Functions, changes.New, changes.TestFiles,
		changes.NewTests} {
		slices.Sort(list)
	}
	return changes
}

// None is whether nothing moved.
func (changes Changes) None() bool {
	return count.None(len(changes.Everything) + len(changes.Functions) +
		len(changes.New) + len(changes.TestFiles) +
		len(changes.NewTests))
}

// Reach is which of the tests there are now, by name to file, the
// changes reach, by what each reached in cov. nothing moved reaches
// nothing; anything moved that the evidence cannot answer for reaches
// every test, and Why says what.
func Reach(cov Coverage, changes Changes, tests map[string]string) Answer {
	answer := Answer{Tests: slices.Sorted(maps.Keys(tests))}
	ran := map[string]Test{}
	for _, test := range cov.Tests {
		ran[test.Name] = test
		answer.Of += test.Seconds
	}
	if changes.None() {
		return answer
	}
	answer.Why = slices.Clone(changes.Everything)
	for _, name := range changes.Functions {
		if !slices.Contains(cov.Measured, name) {
			answer.Why = append(answer.Why,
				name+" was not measured")
		}
	}
	for _, name := range changes.Functions {
		if unreached(cov, name) {
			answer.Why = append(answer.Why, name+unreachedSaid)
		}
	}
	for _, name := range answer.Tests {
		test, collected := ran[name]
		if count.Positive(len(answer.Why)) || !collected ||
			reaches(test, tests[name], changes) {
			answer.Reached = append(answer.Reached, name)
			answer.Seconds += test.Seconds
		}
		if !collected {
			answer.Unknown++
		}
	}
	if count.Positive(len(answer.Reached)) {
		answer.Unmeasured = Unmeasured(cov)
	}
	return answer
}

// Unmeasured is the examples and fuzz targets the collection left out,
// sorted, from the names it kept. benchmarks are not run by go test
// without -bench, and stay out.
func Unmeasured(cov Coverage) []string {
	var got []string
	for _, name := range cov.Left {
		if isTest(name, "Example") || isTest(name, "Fuzz") {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	return got
}

// Run is every name a -run pattern for the answer holds: the tests
// reached, then the examples and fuzz targets not measured.
func (answer Answer) Run() []string {
	return slices.Concat(answer.Reached, answer.Unmeasured)
}

// unreachedSaid is what a reason for an unreached function ends with.
const unreachedSaid = " changed and no measured test reaches it; " +
	"an example or a fuzz seed may"

// unreached is whether a function was measured and no collected test
// reached it. an example or a fuzz seed may have, and the collection
// runs neither.
func unreached(cov Coverage, fn string) bool {
	return slices.Contains(cov.Measured, fn) &&
		!slices.ContainsFunc(cov.Tests, func(test Test) bool {
			return slices.Contains(test.Reached, fn)
		})
}

// reaches is whether one collected test, now in file, is reached:
// reaching everything, in a test file that changed, new, or having
// reached a function that changed.
func reaches(test Test, file string, changes Changes) bool {
	return test.Everything ||
		slices.Contains(changes.TestFiles, test.File) ||
		slices.Contains(changes.TestFiles, file) ||
		slices.Contains(changes.NewTests, test.Name) ||
		slices.ContainsFunc(test.Reached, func(fn string) bool {
			return slices.Contains(changes.Functions, fn)
		})
}

// Pattern is a -run pattern go test takes for exactly these tests.
func Pattern(tests []string) string {
	return "^(" + strings.Join(tests, "|") + ")$"
}
