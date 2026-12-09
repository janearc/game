package main

import (
	"os"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/modules"
	"github.com/janearc/game/internal/repo"
)

// workFile is go's workspace file, which makes a tree with no go.mod at
// its root a stack of modules, checked each by its own.
const workFile = "go.work"

// hasModules is whether this tree holds Go to check: a go.mod at its
// root, or, with no go.work there, a module nested below it. a stack's
// tree, a go.work and no go.mod, is not, as it never was. a tree whose
// modules cannot be listed is, so the check says why.
func hasModules(here repo.Repo) bool {
	if hasGoMod(here) {
		return true
	}
	if _, err := os.Stat(here.Path(workFile)); err == nil {
		return false
	}
	found, err := modules.Find(here.Dir())
	return err != nil || count.Positive(len(found))
}
