// Package fingerprint is what a release was made of: for each Go package,
// its lines of Go and of Go tests, the statements the tests ran, and the
// declared tests and package results, keyed to a commit and its tree.
// doc/game5-fingerprint.md says what is counted and the format.
//
// the fingerprint carries a sha256 of the part of it that is the same
// every time it is taken at one commit. what varies, the time a package
// took, sits after that part and is not hashed. nothing in this package
// prints, reads a clock or writes outside the repository it is given.
package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// Format is the first line of a fingerprint: what it is and which form
// of it this is.
const Format = "fingerprint 2"

// Folder is where a release files its fingerprint, under the repository.
const Folder = config.Game5 + "/metrics"

// FilePrefix and FileSuffix are what a filed fingerprint's name is made
// of, around the release's tag.
const (
	FilePrefix = "fingerprint-"
	FileSuffix = ".txt"
)

// sumLine is the word that begins the line holding the hash.
const sumLine = "sha256 "

// unhashedLine is the line that begins the part that is not hashed.
const unhashedLine = "unhashed"

// thousand is how many tenths of a percent make a whole.
const thousand = 1000

// tenth is how many tenths make one.
const tenth = 10

// Counts is what one package, or all of them, adds up to.
type Counts struct {
	// Code and Tests are lines of Go and lines of Go tests.
	Code, Tests int
	// Statements is how many statements could run, and Covered how
	// many the tests ran.
	Statements, Covered int
	// Declared counts tracked Test and Fuzz declarations across build variants.
	// PackagesPassed counts distinct packages with a passing test result.
	Declared, PackagesPassed int
}

// Package is one Go package: its directory under the repository, "."
// for the top, and what it adds up to.
type Package struct {
	Path string
	Counts
}

// Identity says what the fingerprint was taken of.
type Identity struct {
	// Commit and Tree are HEAD's full hashes.
	Commit, Tree string
	// Dirty is whether tracked files differed from the commit.
	Dirty bool
}

// Body is the part of a fingerprint that is hashed.
type Body struct {
	Identity
	// Packages are sorted by path.
	Packages []Package
	// Total is every package added up.
	Total Counts
}

// Timing is how long go test said a package took, as it said it: seconds
// with a unit, or "(cached)".
type Timing struct {
	Path, Took string
}

// Fingerprint is a body, the hash of its text, and the timings beside
// them, which the hash does not cover.
type Fingerprint struct {
	Body Body
	// Hash is the sha256 of Body.Text(), in hex.
	Hash string
	// Timings are sorted by path.
	Timings []Timing
}

// Source is the Go in one file: its directory, lines of Go or of Go
// tests, and for a test file how many tests it holds.
type Source struct {
	Dir         string
	Code, Tests int
	Functions   int
}

// Cover is the statements of one directory the cover profile names.
type Cover struct {
	Dir                 string
	Statements, Covered int
}

// Result is what go test said of one package: whether it passed, and how
// long it took.
type Result struct {
	Dir    string
	Passed bool
	Took   string
}

// errNoSum is a fingerprint with no line holding its hash.
var errNoSum = errors.New("fingerprint: no sha256 line")

// errMismatch is a fingerprint whose hash is not that of its body.
var errMismatch = errors.New("fingerprint: the sha256 is not of the body")

// Coverage is the share of statements run, in tenths of a percent
// rounded half up from the whole numbers, as "87.5". nothing to run is
// all of it, as game check's report has it.
func (counts Counts) Coverage() string {
	if count.None(counts.Statements) {
		return "100.0"
	}
	tenths := (counts.Covered*thousand + counts.Statements/2) /
		counts.Statements
	return fmt.Sprintf("%d.%d", tenths/tenth, tenths%tenth)
}

// Line is the counts as the words a package or total line holds.
func (counts Counts) Line() string {
	return fmt.Sprintf("code %d tests %d statements %d covered %d "+
		"coverage %s declared %d packages-passed %d", counts.Code, counts.Tests,
		counts.Statements, counts.Covered, counts.Coverage(),
		counts.Declared, counts.PackagesPassed)
}

// add puts other's counts into these.
func (counts *Counts) add(other Counts) {
	counts.Code += other.Code
	counts.Tests += other.Tests
	counts.Statements += other.Statements
	counts.Covered += other.Covered
	counts.Declared += other.Declared
	counts.PackagesPassed += other.PackagesPassed
}

// Text is the body as the bytes that are hashed.
func (body Body) Text() string {
	var said strings.Builder
	fmt.Fprintln(&said, Format)
	fmt.Fprintf(&said, "commit %s\ntree %s\ndirty %t\n", body.Commit,
		body.Tree, body.Dirty)
	for _, pkg := range body.Packages {
		fmt.Fprintf(&said, "package %s %s\n", pkg.Path, pkg.Line())
	}
	fmt.Fprintf(&said, "total %s packages %d\n", body.Total.Line(),
		len(body.Packages))
	return said.String()
}

// Sum is the sha256 of the body's text, in hex.
func (body Body) Sum() string {
	sum := sha256.Sum256([]byte(body.Text()))
	return hex.EncodeToString(sum[:])
}

// Text is the fingerprint as it is printed and filed: the body, its
// hash, then the unhashed timings.
func (made Fingerprint) Text() string {
	var said strings.Builder
	said.WriteString(made.Body.Text())
	fmt.Fprintf(&said, "%s%s\n\n%s\n", sumLine, made.Hash, unhashedLine)
	for _, timing := range made.Timings {
		fmt.Fprintf(&said, "timing %s %s\n", timing.Path, timing.Took)
	}
	return said.String()
}

// Verify is whether the text of a fingerprint holds the sha256 of its
// own body: every byte above the hash line.
func Verify(text string) error {
	at := strings.Index(text, "\n"+sumLine)
	if at < count.Nothing {
		return errNoSum
	}
	body := text[:at+count.One]
	line, _, _ := strings.Cut(text[at+count.One:], "\n")
	sum := sha256.Sum256([]byte(body))
	if strings.TrimPrefix(line, sumLine) != hex.EncodeToString(sum[:]) {
		return errMismatch
	}
	return nil
}
