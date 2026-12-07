package fingerprint

import (
	"cmp"
	"slices"
)

// Build adds what was found into a Fingerprint: the Go of each directory,
// what the cover profile says of it, and what go test said. the same
// inputs in any order give the same fingerprint, so a walk that lists
// files differently cannot change its hash.
//
// a cover or a result for a directory with no Go is left out: it is not
// a package of this tree. so is a cover for a package with no tests: a
// run of only the packages that need running does not list it, and the
// hash must not depend on which run it was.
//
// a package's tests passed when every go test result for it said so, and
// there was one; with none, or a failure, no test of it passed.
func Build(who Identity, sources []Source, covers []Cover,
	results []Result) Fingerprint {
	by := map[string]*Package{}
	for _, source := range sources {
		pkg := packageAt(by, source.Dir)
		pkg.Code += source.Code
		pkg.Tests += source.Tests
		pkg.Declared += source.Functions
	}
	for _, cover := range covers {
		if pkg, found := by[cover.Dir]; found && pkg.Tests > 0 {
			pkg.Statements += cover.Statements
			pkg.Covered += cover.Covered
		}
	}
	timings := settle(by, results)
	made := Fingerprint{Body: Body{Identity: who}, Timings: timings}
	for _, pkg := range by {
		made.Body.Packages = append(made.Body.Packages, *pkg)
	}
	slices.SortFunc(made.Body.Packages, func(one, other Package) int {
		return cmp.Compare(one.Path, other.Path)
	})
	for _, pkg := range made.Body.Packages {
		made.Body.Total.add(pkg.Counts)
	}
	made.Hash = made.Body.Sum()
	return made
}

// packageAt is the package at a directory in by, made if it is not there.
func packageAt(by map[string]*Package, dir string) *Package {
	pkg := by[dir]
	if pkg == nil {
		pkg = &Package{Path: dir}
		by[dir] = pkg
	}
	return pkg
}

// settle marks the tests of each package in by passed when go test said
// ok for it every time, and returns the timings of the packages in by,
// sorted by path, the first time said for each.
func settle(by map[string]*Package, results []Result) []Timing {
	passed := map[string]bool{}
	took := map[string]string{}
	for _, result := range results {
		if _, found := by[result.Dir]; !found {
			continue
		}
		every, seen := passed[result.Dir]
		passed[result.Dir] = result.Passed && (every || !seen)
		if _, said := took[result.Dir]; !said {
			took[result.Dir] = result.Took
		}
	}
	var timings []Timing
	for dir, ok := range passed {
		if ok {
			by[dir].PackagesPassed = 1
		}
		timings = append(timings, Timing{Path: dir, Took: took[dir]})
	}
	slices.SortFunc(timings, func(one, other Timing) int {
		return cmp.Compare(one.Path, other.Path)
	})
	return timings
}
