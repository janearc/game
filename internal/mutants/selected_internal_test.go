package mutants

import (
	"regexp"
	"strings"
	"testing"
)

// the packages of the fixtures here, as a module with a planet, a
// package beneath set that shares its name, and a generator.
func somePackages() []pkg {
	return []pkg{{dir: "."}, {dir: "planet", tested: true},
		{dir: "set/planet", tested: true},
		{dir: "scene/generate", tested: true}}
}

// --package planet is the package whose directory is planet, and not
// set/planet or scene/generate, which --only planet would have reached.
func TestAPackageIsADirectoryAndNotAPattern(t *testing.T) {
	t.Parallel()
	asked := Ask(1, 0).InPackages([]string{"planet"})
	for dir, want := range map[string]bool{"planet": true,
		"set/planet": false, "scene/generate": false, ".": false} {
		if asked.inPackages(dir) != want {
			t.Errorf("planet selects %q: not %v", dir, want)
		}
	}
	pattern := Ask(1, 0).OnlyWhere(regexp.MustCompile("planet"))
	mutant := NewMutant("set/planet/p.go", "F", 1, "+", "-", nil)
	if !pattern.wants(mutant) {
		t.Error("--only planet did not reach set/planet")
	}
}

// the root is named with a dot, and several names select several
// packages; none selects them all.
func TestThePackagesAreTheOnesNamedAndNoneIsAll(t *testing.T) {
	t.Parallel()
	asked := Ask(1, 0).InPackages([]string{".", "scene/generate"})
	if !asked.inPackages(".") || !asked.inPackages("scene/generate") ||
		asked.inPackages("planet") {
		t.Error("the named packages were not the ones selected")
	}
	if !Ask(1, 0).inPackages("planet") {
		t.Error("no --package did not select every package")
	}
}

// an unknown package is refused before anything runs, with the nearest
// names; a known one is not.
func TestAnUnknownPackageIsRefusedWithTheNearestNames(t *testing.T) {
	t.Parallel()
	err := Ask(1, 0).InPackages([]string{"plnet"}).checkPackages(
		somePackages())
	if err == nil || !strings.Contains(err.Error(), `"plnet" (nearest: `+
		"planet, ") {
		t.Errorf("an unknown package: %v", err)
	}
	if err := Ask(1, 0).InPackages([]string{"planet", "."}).
		checkPackages(somePackages()); err != nil {
		t.Errorf("known packages were refused: %v", err)
	}
}

// --only narrows the mutants within the packages selected: the header
// says both.
func TestThePackagesAreInTheHeaderWithOnly(t *testing.T) {
	t.Parallel()
	asked := Ask(2, 0).InPackages([]string{"planet", "."}).
		OnlyWhere(regexp.MustCompile("Draw"))
	said := asked.String()
	if !strings.Contains(said, "packages planet, .") ||
		!strings.Contains(said, "only Draw") {
		t.Errorf("the header says %q", said)
	}
	if asked.wants(NewMutant("planet/p.go", "Orbit", 1, "+", "-", nil)) {
		t.Error("only did not narrow within the package")
	}
	if !asked.wants(NewMutant("planet/p.go", "Draw", 1, "+", "-", nil)) {
		t.Error("only narrowed away a mutant it matches")
	}
}
