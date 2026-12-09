package main

import (
	"fmt"
	"go/version"
	"path/filepath"

	"github.com/janearc/game/internal/modules"
)

// moduleDir is the directory of a module of the repository at root.
func moduleDir(root string, module modules.Module) string {
	return filepath.Join(root, filepath.FromSlash(module.Rel))
}

// modulesToCheck is the modules of the repository at root. a tree with
// no go.mod in it is one module at its root, so a check there asks what
// it has always asked.
func modulesToCheck(root string) ([]modules.Module, error) {
	found, err := modules.Find(root)
	if err != nil || len(found) > 0 {
		return found, err
	}
	return []modules.Module{{Rel: modules.Root}}, nil
}

// inModule is an error said to be of the module in the directory rel
// from the root, so a failure below the root says where it was. the
// root's own is as it was, and so is one given no directory (a test
// group of the root's own module).
func inModule(rel string, err error) error {
	if rel == "" || rel == modules.Root {
		return err
	}
	return fmt.Errorf("in %s: %w", rel, err)
}

// modulesToVet is the modules a check formats and vets. a tree whose
// modules cannot be listed is the root alone: go vet there does not read
// a go.mod below it, and says what is wrong with its own, as it did.
func modulesToVet(root string) []modules.Module {
	found, err := modulesToCheck(root)
	if err != nil {
		return []modules.Module{{Rel: modules.Root}}
	}
	return found
}

// moduleDirsOr is the directory of each module of the repository at
// root, or the root alone when its modules cannot be listed.
func moduleDirsOr(root string) []string {
	found, err := modules.Find(root)
	if err != nil {
		return []string{root}
	}
	out := make([]string, len(found))
	for at, module := range found {
		out[at] = moduleDir(root, module)
	}
	return out
}

// newestGoDir is the directory of the module with the newest go line,
// the root's when none is newer.
//
// gofmt is one run over the whole tree, since it walks directories on
// its own, and it must read the newest syntax any file in the tree uses.
// the toolchain that go picks follows the go.mod of the directory it is
// asked in, so the newest module is the one to ask.
func newestGoDir(root string, mods []modules.Module) string {
	if len(mods) == 0 {
		return root
	}
	newest := mods[0]
	for _, module := range mods[1:] {
		if version.Compare("go"+module.Go, "go"+newest.Go) > 0 {
			newest = module
		}
	}
	return moduleDir(root, newest)
}

// vetEach runs go vet over each module, from the module's directory,
// and stops at the first that fails.
func vetEach(root string, mods []modules.Module, by runner) error {
	for _, module := range mods {
		_, err := by(moduleDir(root, module), "go", "vet", "./...")
		if err != nil {
			return inModule(module.Rel, err)
		}
	}
	return nil
}
