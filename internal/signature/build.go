package signature

import (
	"cmp"
	"path"
	"slices"

	"github.com/janearc/game/internal/count"
)

// File is one tracked file as it was counted.
type File struct {
	// Path is under the repository, with slashes.
	Path string
	// Lines is its lines; none for a binary file.
	Lines int
	// Binary is whether it has a NUL byte near its start.
	Binary bool
}

// Dir is a directory's files, added up. for go it is a package.
type Dir struct {
	// Name is the path under the repository, "." for the top. the
	// total of all directories has the name "total".
	Name string
	// Files is every file in it, binary ones too.
	Files int
	// Binary is how many of the files are binary.
	Binary int
	// Count is the files by language.
	Count [Languages]int
	// Lines is the lines by language.
	Lines [Languages]int
}

// Sum is the lines of every language.
func (dir Dir) Sum() int {
	sum := count.Nothing
	for _, lines := range dir.Lines {
		sum += lines
	}
	return sum
}

// Code is the lines of go that are not tests.
func (dir Dir) Code() int { return dir.Lines[Go] }

// Tests is the lines of go tests.
func (dir Dir) Tests() int { return dir.Lines[GoTest] }

// Other is the lines that are not go, tests or not.
func (dir Dir) Other() int { return dir.Sum() - dir.Code() - dir.Tests() }

// IsPackage is whether the directory has any go or go tests.
func (dir Dir) IsPackage() bool {
	return count.Positive(dir.Code()) || count.Positive(dir.Tests())
}

// Band is a place on the scale of test lines against go lines.
type Band int

// the bands, thinnest first.
const (
	Fewer Band = iota
	AboutAsMany
	Twice
	FiveTimes
	More
	// Bands is how many there are.
	Bands
)

var bandNames = [Bands]string{
	"fewer", "about as many", "twice", "five times", "more",
}

// String is the band as the histogram says it.
func (band Band) String() string { return bandNames[band] }

// the edges of the bands, in tenths of a ratio: under 0.8, under 1.5,
// under 3.5, under 7, and the rest. as chosen here, the middle of each
// band being near 1, 2 and 5.
var edges = [Bands - count.One]int{8, 15, 35, 70}

// tenth is what a ratio is counted in: tenths.
const tenth = 10

// BandOf is where a directory's tests stand against its go. tests with
// no go beside them are in the last band.
func (dir Dir) BandOf() Band {
	if count.None(dir.Code()) {
		return More
	}
	tenths := dir.Tests() * tenth
	for band, edge := range edges {
		if tenths < edge*dir.Code() {
			return Band(band)
		}
	}
	return More
}

// Signature is the weight of a repository.
type Signature struct {
	// Commit says where it was taken: a short hash, with -dirty when
	// the tree has changes. it is empty until Measure sets it.
	Commit string
	// Dirs are the directories with files, by name.
	Dirs []Dir
	// Total is every directory added up.
	Total Dir
	// Packages is how many directories have go or go tests.
	Packages int
	// Spread is how many packages are in each band.
	Spread [Bands]int
}

// Build adds files up into a Signature. the same files in any order
// give the same Signature.
func Build(files []File) Signature {
	by := map[string]*Dir{}
	var sig Signature
	sig.Total.Name = "total"
	for _, file := range files {
		name := path.Dir(file.Path)
		dir := by[name]
		if dir == nil {
			dir = &Dir{Name: name}
			by[name] = dir
		}
		lang := Of(file.Path)
		for _, into := range []*Dir{dir, &sig.Total} {
			into.Files = count.Next(into.Files)
			into.Count[lang] = count.Next(into.Count[lang])
			into.Lines[lang] += file.Lines
			if file.Binary {
				into.Binary = count.Next(into.Binary)
			}
		}
	}
	for _, dir := range by {
		sig.Dirs = append(sig.Dirs, *dir)
	}
	slices.SortFunc(sig.Dirs, func(a, b Dir) int {
		return cmp.Compare(a.Name, b.Name)
	})
	for _, dir := range sig.Dirs {
		if dir.IsPackage() {
			sig.Packages = count.Next(sig.Packages)
			band := dir.BandOf()
			sig.Spread[band] = count.Next(sig.Spread[band])
		}
	}
	return sig
}
