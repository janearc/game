package keys

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/count"
)

// rapidPath is the text that makes the count of checks an input, when
// an import of a package's tests contains it. cmd/game's splitRapid puts
// a package in the rapid group by the same text: the two rules MUST stay
// the same, or a count moves go and not the key.
const rapidPath = "pgregory.net/rapid"

// unversioned ends the name of a module input that nothing names the
// files of and that is outside the tree: an edit there is not seen.
const unversioned = " (unversioned)"

// file is one file an input is made of.
type file struct {
	kind Kind
	name string
}

// For is the key of every package in the module that has tests, in
// import path order. dir is where go is asked and the root of the tree;
// tree is dir's files. a linked package whose directory is inside dir
// is read from tree at its path relative to dir, whatever its module.
func For(
	tree fs.FS, list Lister, dir string, ask Asked,
) ([]Key, error) {
	return ForIn(tree, dir, list, dir, ask)
}

// ForIn is For of the module at dir in a tree rooted at top: go is asked
// at dir, and files are read from tree, top's, and named from top.
//
// A nested module is keyed so, with top its repository: a package it
// links from elsewhere in it, as replace ../ does, is hashed as its own.
func ForIn(
	tree fs.FS, top string, list Lister, dir string, ask Asked,
) ([]Key, error) {
	version, err := list.GoVersion(dir)
	if err != nil {
		return nil, err
	}
	settings, err := list.Settings(dir)
	if err != nil {
		return nil, err
	}
	pkgs, err := list.List(dir)
	if err != nil {
		return nil, err
	}
	world := map[string]*Package{}
	for i := range pkgs {
		world[pkgs[i].ImportPath] = &pkgs[i]
	}
	common := commonInputs(version, settings, ask)
	read := &reader{root: newTree(tree, top), seen: map[string]string{}}
	var keys []Key
	for _, pkg := range testable(pkgs) {
		inputs, err := read.inputs(world, pkg)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, common...)
		if importsRapid(pkg) {
			inputs = append(inputs, rapidInput(ask))
		}
		order(inputs)
		inputs = slices.Compact(inputs)
		keys = append(keys, Key{
			Package: pkg.ImportPath,
			Inputs:  inputs,
			Sum:     sum(pkg.ImportPath, inputs),
		})
	}
	return keys, nil
}

// testable is the packages of the main module that have tests, by
// import path. A test variant has a ForTest, a package only a
// dependency of what was asked has DepOnly.
func testable(pkgs []Package) []*Package {
	var got []*Package
	for i := range pkgs {
		pkg := &pkgs[i]
		hasTests := count.Positive(len(pkg.TestGoFiles)) ||
			count.Positive(len(pkg.XTestGoFiles))
		if hasTests && pkg.ForTest == "" && !pkg.DepOnly &&
			pkg.Module != nil && pkg.Module.Main {
			got = append(got, pkg)
		}
	}
	slices.SortFunc(got, func(a, b *Package) int {
		return strings.Compare(a.ImportPath, b.ImportPath)
	})
	return got
}

// commonInputs are the inputs every package has: the go version, the
// build settings, the flags and the variables asked for.
func commonInputs(
	version string, settings map[string]string, ask Asked,
) []Input {
	got := []Input{
		{GoVersion, "go", digest(version)},
		{Flag, "flags", words(ask.Flags)},
	}
	for name, value := range settings {
		got = append(got, Input{Build, name, digest(value)})
	}
	getenv := ask.Getenv
	if getenv == nil {
		getenv = os.LookupEnv
	}
	for _, name := range ask.Environ {
		// "=" and "-" cannot be mistaken for each other, so an empty
		// value and an unset one differ.
		value := "-"
		if set, ok := getenv(name); ok {
			value = "=" + set
		}
		got = append(got, Input{Environ, name, digest(value)})
	}
	return got
}

// importsRapid is whether the package's tests import rapid.
func importsRapid(pkg *Package) bool {
	contains := func(path string) bool {
		return strings.Contains(path, rapidPath)
	}
	return slices.ContainsFunc(pkg.TestImports, contains) ||
		slices.ContainsFunc(pkg.XTestImports, contains)
}

// rapidInput is the count of checks, as an input.
func rapidInput(ask Asked) Input {
	return Input{Rapid, "checks", digest(strconv.Itoa(ask.RapidChecks))}
}

// tree is the root of what is keyed, stated once: the files, read by
// path relative to the root, and the root as go may spell it. go gives
// the directory a symbolic link points to, so a root reached through
// one is told by both names.
type tree struct {
	files fs.FS
	roots []string
	// relative is each absolute directory's spelling from the root,
	// empty when it is outside.
	relative map[string]string
}

// newTree is the files of dir, which is the root.
func newTree(files fs.FS, dir string) tree {
	var roots []string
	if abs, err := filepath.Abs(dir); err == nil {
		roots = append(roots, abs)
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			roots = append(roots, real)
		}
	}
	return tree{files: files, roots: roots, relative: make(map[string]string)}
}

// within is where a package's directory is relative to the root, and
// whether it is inside it. a directory go did not give, as for a
// package of no module, is outside.
//
// a directory is inside when it is under the root by any spelling of
// either: a link may name the root, the directory or both. a directory
// that is not absolute cannot be told from one inside: an error.
func (root tree) within(dir string) (string, bool, error) {
	if dir == "" {
		return "", false, nil
	}
	if !filepath.IsAbs(dir) {
		return "", false, fmt.Errorf("directory %q cannot be made "+
			"relative to the tree %q", dir, root.roots)
	}
	if rel, found := root.relative[dir]; found {
		return rel, rel != "", nil
	}
	for _, spelling := range spellings(dir) {
		for _, at := range root.roots {
			// a directory outside gives "..", or nothing at all
			rel, _ := filepath.Rel(at, spelling)
			if filepath.IsLocal(rel) {
				root.relative[dir] = filepath.ToSlash(rel)
				return root.relative[dir], true, nil
			}
		}
	}
	root.relative[dir] = ""
	return "", false, nil
}

// reader reads files from the tree, each once.
type reader struct {
	root tree
	seen map[string]string
}

// digestOf is the sha256 of a file's bytes, in hex.
func (read *reader) digestOf(name string) (string, error) {
	if got, ok := read.seen[name]; ok {
		return got, nil
	}
	data, err := fs.ReadFile(read.root.files, name)
	if err != nil {
		return "", err
	}
	got := digest(string(data))
	read.seen[name] = got
	return got, nil
}

// inputs are the inputs of a package's key that are files, and the
// modules it links.
func (read *reader) inputs(
	world map[string]*Package, pkg *Package,
) ([]Input, error) {
	test, ok := world[pkg.ImportPath+".test"]
	if !ok {
		return nil, fmt.Errorf("go list: no %s.test", pkg.ImportPath)
	}
	dir, inside, err := read.root.within(pkg.Dir)
	if err != nil {
		return nil, err
	}
	if !inside {
		return nil, fmt.Errorf("%s is in %q, outside the tree",
			pkg.ImportPath, pkg.Dir)
	}
	files := pkg.files(dir, true)
	var got []Input
	modules := map[string]Input{}
	for _, dep := range test.Deps {
		linked := world[base(dep)]
		if linked == nil || linked == pkg || linked.Module == nil {
			continue
		}
		from, inside, err := read.root.within(linked.Dir)
		if err != nil {
			return nil, err
		}
		if inside {
			files = append(files, linked.files(from, false)...)
		}
		if !linked.Module.Main || !inside {
			in := moduleInput(linked.Module, inside)
			modules[in.Name] = in
		}
	}
	data, err := read.testdata(dir)
	if err != nil {
		return nil, err
	}
	files = append(files, data...)
	for _, one := range files {
		sum, err := read.digestOf(one.name)
		if err != nil {
			return nil, err
		}
		got = append(got, Input{one.kind, one.name, sum})
	}
	for _, in := range modules {
		got = append(got, in)
	}
	return got, nil
}

// base is an import path without the test it was built for:
// "p [p.test]" is p.
func base(importPath string) string {
	before, _, _ := strings.Cut(importPath, " [")
	return before
}

// unversioned is whether nothing but the files names the module: go
// gives no version for a module of a workspace, and a replacement by a
// directory has none.
func (mod *Mod) unversioned() bool {
	return mod.Version == "" ||
		mod.Replace != nil && mod.Replace.Version == ""
}

// moduleInput is a linked module other than the keyed one: its version,
// and what it is replaced by if go says so. seen is whether its package
// is inside the tree, and so keyed by its files too. a module whose
// files are not seen and that no version names says so in its name.
func moduleInput(mod *Mod, seen bool) Input {
	parts := []string{mod.Version}
	if mod.Replace != nil {
		parts = append(parts, mod.Replace.Path, mod.Replace.Version)
	}
	name := mod.Path
	if !seen && mod.unversioned() {
		name += unversioned
	}
	return Input{Module, name, words(parts)}
}

// files are the package's source files and its embedded files, found in
// dir; the tests' as well when withTests.
func (pkg *Package) files(dir string, withTests bool) []file {
	sources := [][]string{
		pkg.GoFiles, pkg.CgoFiles, pkg.CFiles, pkg.CXXFiles,
		pkg.MFiles, pkg.HFiles, pkg.FFiles, pkg.SFiles,
		pkg.SwigFiles, pkg.SwigCXXFiles, pkg.SysoFiles,
	}
	embeds := [][]string{pkg.EmbedFiles}
	if withTests {
		sources = append(sources, pkg.TestGoFiles, pkg.XTestGoFiles)
		embeds = append(embeds, pkg.TestEmbedFiles, pkg.XTestEmbedFiles)
	}
	var got []file
	for _, names := range sources {
		for _, name := range names {
			got = append(got, file{Source, path.Join(dir, name)})
		}
	}
	for _, names := range embeds {
		for _, name := range names {
			got = append(got, file{Embed, path.Join(dir, name)})
		}
	}
	return got
}

// testdata is every file under the package's testdata, if it has one.
func (read *reader) testdata(dir string) ([]file, error) {
	root := path.Join(dir, "testdata")
	var got []file
	err := fs.WalkDir(read.root.files, root,
		func(at string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) && at == root {
				return nil
			}
			if err == nil && !entry.IsDir() {
				got = append(got, file{Testdata, at})
			}
			return err
		})
	return got, err
}

// spellings is the names of a directory to ask about: as given, and
// with its symbolic links resolved when it can be. a directory that
// cannot be resolved, as one that is not there, is only as given.
func spellings(dir string) []string {
	got := []string{dir}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		got = append(got, real)
	}
	return got
}
