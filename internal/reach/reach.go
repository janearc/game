// Package reach says which of a package's tests a change reaches: it
// collects, once, what each test reached by function and what the
// source was, and later compares the source with it. it advises; it
// never decides what runs. doc/game5-reach.md says the rules.
package reach

import (
	"time"

	"github.com/janearc/game/internal/keys"
)

// Runner starts a program in dir and gives back what it printed: game's
// runner, or a test's mock of one.
type Runner interface {
	Run(dir, name string, args ...string) (string, error)
}

// Test is what one test did when it ran alone.
type Test struct {
	// Name is the test's name, as -test.list gives it.
	Name string
	// File is the test file it is written in.
	File string
	// Seconds is what it takes in a plain run of its package, as go test
	// -json says; the wall time of its own run, at the collection's load,
	// only when the plain run did not say.
	Seconds float64
	// Passed is whether it passed alone.
	Passed bool
	// Everything is set when what it reached is not known: it failed,
	// timed out, or its profile could not be read. it is then taken to
	// reach everything.
	Everything bool
	// Reached is the functions it reached, as dir/file.go:Name.
	Reached []string
}

// Coverage is the coverage evidence of one package, at one key.
type Coverage struct {
	Package, Sum string
	// When is when the collection ended.
	When time.Time
	// Seconds is the wall time of the whole collection.
	Seconds float64
	// Tests is every test that ran, by name.
	Tests []Test
	// Left is what -test.list gave that is not a test: benchmarks,
	// fuzz targets and examples.
	Left []string
	// Measured is every function a profile had a block in.
	Measured []string
}

// Hashes is what the source of a test binary was, by hash.
type Hashes struct {
	// Functions is each function outside the test files, by
	// dir/file.go:Name.
	Functions map[string]string
	// Files is each go file outside the test files, outside its
	// functions.
	Files map[string]string
	// TestFiles is each test file of the package, whole.
	TestFiles map[string]string
	// TestOutside is each test file outside its tests, benchmarks,
	// fuzz targets and examples.
	TestOutside map[string]string
	// Tests is the file of each test, by name.
	Tests map[string]string
}

// Source is the ast evidence of one package: its key and its hashes.
type Source struct {
	Key    keys.Key
	Hashes Hashes
}

// Changes is what moved between the evidence and now.
type Changes struct {
	// Everything is why every test is reached; empty when nothing
	// says so.
	Everything []string
	// Functions is the functions changed or removed.
	Functions []string
	// New is the functions that are new.
	New []string
	// TestFiles is the test files changed.
	TestFiles []string
	// NewTests is the tests that are new.
	NewTests []string
}

// Answer is which tests a change reaches.
type Answer struct {
	// Why is why every test is reached; empty when not every one is.
	Why []string
	// Reached is the tests reached, sorted.
	Reached []string
	// Tests is every test there is now, sorted.
	Tests []string
	// Unmeasured is the examples and fuzz targets of the package, sorted,
	// when anything is reached: go test runs them, the collection did
	// not, and none is known to be unreached. their cost is not known.
	Unmeasured []string
	// Seconds is what the reached tests cost when collected.
	Seconds float64
	// Unknown is how many reached tests have no cost: new ones.
	Unknown int
	// Of is what every collected test cost.
	Of float64
}
