package fingerprint_test

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/fingerprint"
)

// who is a commit, as the tests take a fingerprint of it.
var who = fingerprint.Identity{
	Commit: "1111111111111111111111111111111111111111",
	Tree:   "2222222222222222222222222222222222222222",
}

// sources are the Go of two packages, and the root, as a walk lists them.
func sources() []fingerprint.Source {
	return []fingerprint.Source{
		{Dir: "b", Code: 10},
		{Dir: "a", Code: 20},
		{Dir: "a", Tests: 30, Functions: 3},
		{Dir: ".", Code: 5},
		{Dir: "b", Tests: 40, Functions: 4},
	}
}

// covers are the statements each package's tests ran.
func covers() []fingerprint.Cover {
	return []fingerprint.Cover{
		{Dir: "b", Statements: 8, Covered: 4},
		{Dir: "a", Statements: 10, Covered: 10},
		{Dir: "a", Statements: 2, Covered: 1},
		{Dir: ".", Statements: 1, Covered: 0},
	}
}

// results are what go test said of the packages with tests.
func results() []fingerprint.Result {
	return []fingerprint.Result{
		{Dir: "b", Passed: true, Took: "0.200s"},
		{Dir: "a", Passed: true, Took: "(cached)"},
	}
}

// made is the fingerprint of the inputs above.
func made() fingerprint.Fingerprint {
	return fingerprint.Build(who, sources(), covers(), results())
}

// the half of the fingerprint that is hashed: packages sorted, the counts
// summed over files, totals, and a hash of exactly the body's text.
func TestBuildSortsSumsAndHashesTheBody(t *testing.T) {
	got := made()
	paths := []string{}
	for _, pkg := range got.Body.Packages {
		paths = append(paths, pkg.Path)
	}
	if !slices.Equal(paths, []string{".", "a", "b"}) {
		t.Fatalf("packages %v", paths)
	}
	want := fingerprint.Package{Path: "a", Counts: fingerprint.Counts{
		Code: 20, Tests: 30, Statements: 12, Covered: 11,
		Declared: 3, PackagesPassed: 1}}
	if got.Body.Packages[1] != want {
		t.Fatalf("a is %+v, want %+v", got.Body.Packages[1], want)
	}
	total := fingerprint.Counts{Code: 35, Tests: 70, Statements: 20,
		Covered: 15, Declared: 7, PackagesPassed: 2}
	if got.Body.Total != total {
		t.Fatalf("total %+v, want %+v", got.Body.Total, total)
	}
	sum := sha256.Sum256([]byte(got.Body.Text()))
	if got.Hash != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash %s is not the sha256 of the body", got.Hash)
	}
}

// the body's text, so a change to the format is a change a test sees.
func TestBodyTextIsTheFormat(t *testing.T) {
	text := made().Body.Text()
	for _, line := range []string{
		"fingerprint 2\ncommit " + who.Commit + "\ntree " + who.Tree +
			"\ndirty false\n",
		"package . code 5 tests 0 statements 0 covered 0 " +
			"coverage 100.0 declared 0 packages-passed 0\n",
		"package a code 20 tests 30 statements 12 covered 11 " +
			"coverage 91.7 declared 3 packages-passed 1\n",
		"total code 35 tests 70 statements 20 covered 15 " +
			"coverage 75.0 declared 7 packages-passed 2 packages 3\n",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("no %q in\n%s", line, text)
		}
	}
}

// the same inputs, taken again, are the same fingerprint, byte for byte.
func TestTheSameCommitGivesTheSameHash(t *testing.T) {
	one, other := made(), made()
	if one.Hash != other.Hash || one.Text() != other.Text() {
		t.Fatal("two takings differ")
	}
}

// the unhashed half: timings are in the text, after the hash, and what
// they say does not change the hash.
func TestTimingsAreBesideTheHashAndNotInIt(t *testing.T) {
	slow := []fingerprint.Result{
		{Dir: "b", Passed: true, Took: "99.000s"},
		{Dir: "a", Passed: true, Took: "0.001s"},
	}
	one := made()
	other := fingerprint.Build(who, sources(), covers(), slow)
	if one.Hash != other.Hash {
		t.Fatal("a package taking longer changed the hash")
	}
	if one.Text() == other.Text() {
		t.Fatal("the timings are not in the text")
	}
	if !strings.Contains(one.Text(), "unhashed\ntiming a (cached)\n"+
		"timing b 0.200s\n") {
		t.Fatalf("timings not after the hash:\n%s", one.Text())
	}
	body, _, _ := strings.Cut(one.Text(), "sha256 ")
	if strings.Contains(body, "0.200s") || strings.Contains(body, "cached") {
		t.Fatal("a timing is above the hash")
	}
}

// the anti-tests: each input, changed, changes the hash.
func TestAntiEveryInputChangesTheHash(t *testing.T) {
	base := made().Hash
	changed := map[string]fingerprint.Fingerprint{}
	edit := func(name string, mutate func(*fingerprint.Identity,
		[]fingerprint.Source, []fingerprint.Cover, []fingerprint.Result)) {
		id, src, cov, res := who, sources(), covers(), results()
		mutate(&id, src, cov, res)
		changed[name] = fingerprint.Build(id, src, cov, res)
	}
	type inputs = func(*fingerprint.Identity, []fingerprint.Source,
		[]fingerprint.Cover, []fingerprint.Result)
	for name, mutate := range map[string]inputs{
		"a changed test line": func(_ *fingerprint.Identity,
			src []fingerprint.Source, _ []fingerprint.Cover,
			_ []fingerprint.Result) {
			src[2].Tests++
		},
		"a changed line of code": func(_ *fingerprint.Identity,
			src []fingerprint.Source, _ []fingerprint.Cover,
			_ []fingerprint.Result) {
			src[0].Code++
		},
		"a changed test count": func(_ *fingerprint.Identity,
			src []fingerprint.Source, _ []fingerprint.Cover,
			_ []fingerprint.Result) {
			src[2].Functions++
		},
		"a changed covered count": func(_ *fingerprint.Identity,
			_ []fingerprint.Source, cov []fingerprint.Cover,
			_ []fingerprint.Result) {
			cov[0].Covered++
		},
		"a changed statement count": func(_ *fingerprint.Identity,
			_ []fingerprint.Source, cov []fingerprint.Cover,
			_ []fingerprint.Result) {
			cov[1].Statements++
		},
		"a failing package": func(_ *fingerprint.Identity,
			_ []fingerprint.Source, _ []fingerprint.Cover,
			res []fingerprint.Result) {
			res[0].Passed = false
		},
		"another commit": func(id *fingerprint.Identity,
			_ []fingerprint.Source, _ []fingerprint.Cover,
			_ []fingerprint.Result) {
			id.Commit = strings.Repeat("3", len(id.Commit))
		},
		"another tree": func(id *fingerprint.Identity,
			_ []fingerprint.Source, _ []fingerprint.Cover,
			_ []fingerprint.Result) {
			id.Tree = strings.Repeat("3", len(id.Tree))
		},
		"a dirty tree": func(id *fingerprint.Identity,
			_ []fingerprint.Source, _ []fingerprint.Cover,
			_ []fingerprint.Result) {
			id.Dirty = true
		},
	} {
		edit(name, mutate)
	}
	for name, got := range changed {
		if got.Hash == base {
			t.Errorf("%s did not change the hash", name)
		}
	}
}

// the anti-test for the walk: the files, covers and results in another
// order are the same fingerprint, text and all.
func TestAntiAReorderedWalkDoesNotChangeIt(t *testing.T) {
	src, cov, res := sources(), covers(), results()
	slices.Reverse(src)
	slices.Reverse(cov)
	slices.Reverse(res)
	src = append(src[2:], src[:2]...)
	got := fingerprint.Build(who, src, cov, res)
	want := made()
	if got.Hash != want.Hash || got.Text() != want.Text() {
		t.Fatalf("a reordered walk changed it:\n%s\n%s", got.Text(),
			want.Text())
	}
}

// a cover or a result for a directory with no Go is not a package, and
// leaves the fingerprint as it was.
func TestAntiAStrangerDirectoryIsNotAPackage(t *testing.T) {
	cov := append(covers(), fingerprint.Cover{Dir: "x", Statements: 9,
		Covered: 9})
	res := append(results(), fingerprint.Result{Dir: "x", Passed: true})
	got := fingerprint.Build(who, sources(), cov, res)
	if got.Text() != made().Text() {
		t.Fatalf("a directory with no Go is in it:\n%s", got.Text())
	}
}

// a package's tests passed only when go said ok every time, and said it.
func TestPackagesPassedNeedAnOkEveryTime(t *testing.T) {
	for name, res := range map[string][]fingerprint.Result{
		"none said":         nil,
		"failed":            {{Dir: "a", Passed: false}},
		"ok then failed":    {{Dir: "a", Passed: true}, {Dir: "a"}},
		"failed then ok":    {{Dir: "a"}, {Dir: "a", Passed: true}},
		"another's ok only": {{Dir: "b", Passed: true}},
	} {
		got := fingerprint.Build(who, sources(), covers(), res)
		if passed := got.Body.Packages[1].PackagesPassed; passed != 0 {
			t.Errorf("%s: %d passed, want none", name, passed)
		}
	}
	twice := []fingerprint.Result{{Dir: "a", Passed: true},
		{Dir: "a", Passed: true, Took: "later"}}
	got := fingerprint.Build(who, sources(), covers(), twice)
	if got.Body.Packages[1].PackagesPassed != 1 || len(got.Timings) != 1 {
		t.Fatalf("two oks: %+v, %v", got.Body.Packages[1], got.Timings)
	}
}

// coverage in tenths, rounded half up from the whole numbers.
func TestCoverageIsRoundedHalfUpInTenths(t *testing.T) {
	for _, each := range []struct {
		covered, statements int
		want                string
	}{
		{0, 0, "100.0"}, {1, 3, "33.3"}, {2, 3, "66.7"}, {1, 8, "12.5"},
		{1, 16, "6.3"}, {5, 5, "100.0"}, {0, 7, "0.0"},
	} {
		counts := fingerprint.Counts{Covered: each.covered,
			Statements: each.statements}
		if got := counts.Coverage(); got != each.want {
			t.Errorf("%d of %d is %s, want %s", each.covered,
				each.statements, got, each.want)
		}
	}
}

// a filed fingerprint says it is its own: the hash is of what is above.
func TestVerifyKnowsItsOwnBody(t *testing.T) {
	text := made().Text()
	if err := fingerprint.Verify(text); err != nil {
		t.Fatal(err)
	}
	// timings may be anything: they are not hashed
	loud := strings.Replace(text, "0.200s", "77s", 1)
	if err := fingerprint.Verify(loud); err != nil {
		t.Fatalf("a timing broke the hash: %v", err)
	}
}

// the anti-test: a body changed after it was hashed, or with no hash,
// does not verify.
func TestAntiVerifyRefusesAChangedBody(t *testing.T) {
	text := made().Text()
	changed := strings.Replace(text, "tests 30", "tests 31", 1)
	if err := fingerprint.Verify(changed); err == nil ||
		!strings.Contains(err.Error(), "not of the body") {
		t.Fatalf("changed body: %v", err)
	}
	body, _, _ := strings.Cut(text, "sha256 ")
	if err := fingerprint.Verify(body); err == nil ||
		!strings.Contains(err.Error(), "no sha256") {
		t.Fatalf("no hash: %v", err)
	}
}
