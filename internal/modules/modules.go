// Package modules finds the Go modules in a repository, and says which
// of them owns a file. A repository may hold one module at its root and
// others nested below it; every verb that walks them asks here.
package modules

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// Root is the Rel of the module at the top of the repository.
const Root = "."

// goMod is the file that makes a directory a module.
const goMod = "go.mod"

// Module is one module of a repository.
type Module struct {
	// Rel is the module's directory from the repository root, slash
	// separated; Root for the module at the top.
	Rel string
	// Path is the module path its go.mod declares.
	Path string
	// Go is the version on its go line, empty when it has none.
	Go string
}

// Skipped is whether the search for modules passes over a directory, as
// go does, and over vendored trees and bin at the root.
func Skipped(root, path, name string) bool {
	switch name {
	case ".git", "testdata", "vendor", "node_modules":
		return true
	case "bin":
		return filepath.Dir(path) == root
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// Dirs is the directories under root holding a go.mod, relative to root,
// in the order the walk meets them. A directory git ignores is not gone
// into: one a script fills is no module of the repository. Outside a git
// tree nothing is ignored. It reads no go.mod.
func Dirs(root string) ([]string, error) {
	walked, err := walk(root)
	if err != nil {
		return nil, err
	}
	return walked.out, nil
}

// GoFiles is the Go files under root that the search for modules would
// read, relative to root and slash separated, in the order the walk
// meets them: none in a directory it passes over, and none whose name
// starts with a dot, as gofmt passes those by.
func GoFiles(root string) ([]string, error) {
	walked, err := walk(root)
	if err != nil {
		return nil, err
	}
	return walked.goFiles, nil
}

// walk is the search of the tree at root, done.
func walk(root string) (*finding, error) {
	walked := &finding{root: root, rules: ignoresOf(root)}
	if err := filepath.WalkDir(root, walked.visit); err != nil {
		return nil, err
	}
	return walked, nil
}

// finding is a walk of a tree for its modules, the ignore rules heard
// so far, the directories found so far, and the Go files met.
type finding struct {
	root    string
	rules   *ignores
	out     []string
	goFiles []string
}

// goSuffix ends the name of a Go file, and hiddenMark starts the name
// of one gofmt passes by.
const (
	goSuffix   = ".go"
	hiddenMark = "."
)

// visit reads one entry: a directory is gone into or passed over, a
// go.mod names its directory a module, and a Go file is kept.
func (found *finding) visit(path string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if entry.IsDir() {
		return found.enter(path, entry.Name())
	}
	// the path is under the root the walk began at, so Rel can say it.
	rel, _ := filepath.Rel(found.root, path)
	name := entry.Name()
	if name == goMod {
		found.out = append(found.out, filepath.Dir(rel))
	}
	if entry.Type().IsRegular() && strings.HasSuffix(name, goSuffix) &&
		!strings.HasPrefix(name, hiddenMark) {
		found.goFiles = append(found.goFiles, filepath.ToSlash(rel))
	}
	return nil
}

// enter is whether the walk goes into a directory: the root always, and
// below it none go skips or git ignores. One gone into has its
// .gitignore heard.
func (found *finding) enter(path, name string) error {
	// the path is under the root the walk began at, so Rel can say it.
	rel, _ := filepath.Rel(found.root, path)
	passed := rel != Root && (Skipped(found.root, path, name) ||
		found.rules.ignored(rel))
	if passed {
		return filepath.SkipDir
	}
	found.rules.hearAt(rel)
	return nil
}

// Find is every module under root, the root's own first and the rest in
// order of Rel. A go.mod that cannot be read is an error naming its
// directory. A tree with no go.mod has no modules.
func Find(root string) ([]Module, error) {
	dirs, err := Dirs(root)
	if err != nil {
		return nil, err
	}
	found := make([]Module, 0, len(dirs))
	for _, dir := range dirs {
		module, err := read(root, dir)
		if err != nil {
			return nil, err
		}
		found = append(found, module)
	}
	slices.SortFunc(found, order)
	return found, nil
}

// read is the module in dir, a directory under root.
func read(root, dir string) (Module, error) {
	rel := filepath.ToSlash(dir)
	body, err := os.ReadFile(filepath.Join(root, dir, goMod))
	if err != nil {
		return Module{}, fmt.Errorf("modules: %s: %w", rel, err)
	}
	file, err := modfile.Parse(goMod, body, nil)
	if err != nil {
		return Module{}, fmt.Errorf("modules: %s: %w", rel, err)
	}
	module := Module{Rel: rel}
	if file.Module != nil {
		module.Path = file.Module.Mod.Path
	}
	if file.Go != nil {
		module.Go = file.Go.Version
	}
	return module, nil
}

// order puts the root module first and the others by Rel.
func order(left, right Module) int {
	switch {
	case left.Rel == right.Rel:
		return 0
	case left.Rel == Root:
		return -1
	case right.Rel == Root:
		return 1
	}
	return strings.Compare(left.Rel, right.Rel)
}

// Of is the module that owns a file or directory, given from the
// repository root and slash separated: the one with the longest Rel that
// holds it. The root module owns what no nested module does. It is false
// when no module holds it, as in a tree with no root go.mod.
func Of(mods []Module, rel string) (Module, bool) {
	var owner Module
	var owned bool
	for _, module := range mods {
		if !holds(module.Rel, rel) {
			continue
		}
		if !owned || len(module.Rel) > len(owner.Rel) {
			owner, owned = module, true
		}
	}
	return owner, owned
}

// holds is whether a path is the directory dir or below it. dir is whole
// path elements: azazel does not hold azazelx.
func holds(dir, path string) bool {
	return dir == Root || path == dir || strings.HasPrefix(path, dir+"/")
}
