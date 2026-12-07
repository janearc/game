package main

import (
	"slices"
	"strings"
	"testing"
)

// --package is told as the directories, comma apart; none is none.
func TestPackageIsToldAsDirectories(t *testing.T) {
	t.Parallel()
	told, err := mutantsAsked(mustCall(t, "mutants",
		[]string{"--package", "planet,scene/generate,."}))
	if err != nil || !slices.Equal(told.packages,
		[]string{"planet", "scene/generate", "."}) {
		t.Errorf("%+v, %v", told, err)
	}
	empty, err := mutantsAsked(mustCall(t, "mutants", []string{"--package="}))
	if err == nil || len(empty.packages) != 0 {
		t.Fatalf("explicit empty selection: %+v, %v", empty, err)
	}
	none, _ := mutantsAsked(mustCall(t, "mutants", nil))
	if len(none.packages) != 0 {
		t.Errorf("no --package gave %v", none.packages)
	}
}

// --package fast runs fast's mutants and none of slow's: the header
// says the packages, and slow's suite is never run.
func TestPackageRunsOnlyThatPackage(t *testing.T) {
	t.Setenv("GOWORK", "off")
	var said strings.Builder
	dir := mixTree(t)
	err := argsMutate(t, repoAt(dir), []string{"--workers", "2",
		"--package", "fast"}, &said)
	if err != nil {
		t.Fatalf("run: %v\n%s", err, said.String())
	}
	if !strings.Contains(said.String(), "mutants: 4 run; killed 4") {
		t.Errorf("a run of fast alone said:\n%s", said.String())
	}
	for _, path := range outcomeFiles(t, dir) {
		if strings.Contains(path, "slow") {
			t.Errorf("a run of fast filed an outcome of slow: %s", path)
		}
	}
	if len(outcomeFiles(t, dir)) != 4 {
		t.Errorf("filed %v", outcomeFiles(t, dir))
	}
}

// the anti-test: a package that is not there is refused before anything
// runs, with the nearest names, and a pattern is not a name.
func TestAnUnknownPackageIsRefusedBeforeAnythingRuns(t *testing.T) {
	t.Setenv("GOWORK", "off")
	for _, name := range []string{"fats", "fa.*"} {
		var said strings.Builder
		err := argsMutate(t, repoAt(mixTree(t)), []string{"--package",
			name}, &said)
		if err == nil || !strings.Contains(err.Error(), "no such package") ||
			!strings.Contains(err.Error(), "fast") ||
			strings.Contains(said.String(), "unchanged:") {
			t.Errorf("%q: %v\n%s", name, err, said.String())
		}
	}
}

// --only narrows within the packages selected: with a name nothing
// matches, nothing runs there.
func TestOnlyNarrowsWithinThePackagesSelected(t *testing.T) {
	t.Setenv("GOWORK", "off")
	var said strings.Builder
	argsMutate(t, repoAt(mixTree(t)), []string{"--workers", "2",
		"--package", "fast", "--only", "nonesuch"}, &said)
	if !strings.Contains(said.String(), "mutants: 0 run") {
		t.Errorf("--only inside --package said:\n%s", said.String())
	}
}
