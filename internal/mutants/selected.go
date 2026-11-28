package mutants

import (
	"fmt"
	"slices"
	"strings"
)

// InPackages is the options limited to the packages in these
// directories from the module root, as the run's own lines name them:
// planet, scene/generate, and . for the root. a name is a directory,
// never a pattern. only still narrows the mutants within them.
func (asked Options) InPackages(dirs []string) Options {
	asked.packages = dirs
	return asked
}

// inPackages is whether the package in dir is one the run is limited
// to, which is every package when it is limited to none.
func (asked Options) inPackages(dir string) bool {
	return len(asked.packages) == 0 || slices.Contains(asked.packages, dir)
}

// nearestCount is how many names an unknown package is answered with.
const nearestCount = 3

// checkPackages is nothing when every package asked for is one the
// module has, and otherwise the refusal naming each unknown one and the
// nearest names there are. it is made before anything runs.
func (asked Options) checkPackages(pkgs []pkg) error {
	var known []string
	for _, each := range pkgs {
		known = append(known, each.dir)
	}
	var unknown []string
	for _, name := range asked.packages {
		if !slices.Contains(known, name) {
			unknown = append(unknown, fmt.Sprintf("%q (nearest: %s)",
				name, strings.Join(nearest(name, known), ", ")))
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	return fmt.Errorf("--package: no such package: %s; a package is "+
		"its directory from the module root, as the run's lines name "+
		"it", strings.Join(unknown, "; "))
}

// nearest is the names closest to name by edit distance, nearest first,
// at most nearestCount of them.
func nearest(name string, known []string) []string {
	ranked := slices.Clone(known)
	slices.SortStableFunc(ranked, func(one, other string) int {
		return distance(name, one) - distance(name, other)
	})
	if len(ranked) > nearestCount {
		ranked = ranked[:nearestCount]
	}
	return ranked
}

// distance is the number of single-character edits between two words.
func distance(one, other string) int {
	before := make([]int, len(other)+1)
	for at := range before {
		before[at] = at
	}
	for at, left := range []rune(one) {
		row := make([]int, len(other)+1)
		row[0] = at + 1
		for into, right := range []rune(other) {
			cost := 1
			if left == right {
				cost = 0
			}
			row[into+1] = min(row[into]+1, before[into+1]+1,
				before[into]+cost)
		}
		before = row
	}
	return before[len(other)]
}
