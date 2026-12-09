package main

// reach over a repository of more than one module: each package is
// collected in its own module, and named from the repository root, as
// its key names its files. a repository of one module is reached as it
// always was.

import (
	"fmt"
	"path"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/modules"
)

// reachScope is what reach knows of the repository at dir: the path of
// its root module, and every module when there are nested ones, nil for
// one module.
type reachScope struct {
	dir, module string
	found       []modules.Module
}

// reachScopeOf is the scope of the repository at dir.
func reachScopeOf(dir string) (reachScope, error) {
	found, err := modulesUnder(dir, nil)
	if err != nil {
		return reachScope{}, err
	}
	return reachScope{dir: dir, module: config.Module(dir),
		found: withNested(found)}, nil
}

// keys is the key of every package with tests of every module.
func (scope reachScope) keys(cfg config.Config, by runner,
	measured bool) ([]keys.Key, error) {
	return keysAcross(scope.dir, scope.found, cfg, by, measured)
}

// name is a package as reach says it.
func (scope reachScope) name(importPath string) string {
	if scope.found == nil {
		return shortName(scope.module, importPath)
	}
	return namedIn(scope.found)(importPath)
}

// moduleOf is the path of the module that holds a package, and its
// directory from the root, empty for the root's own.
func (scope reachScope) moduleOf(importPath string) (string, string) {
	owner, _, owned := modules.OfPath(scope.found, importPath)
	if scope.found == nil || !owned || owner.Rel == modules.Root {
		return scope.module, ""
	}
	return owner.Path, owner.Rel
}

// keyed is the key of the package a word names: as keyNamed has it for
// one module; for nested ones, an import path, or a folder from the
// repository root, which the module that holds it names.
func (scope reachScope) keyed(made []keys.Key, word string) (keys.Key,
	error) {
	if scope.found == nil {
		return keyNamed(made, scope.module, word)
	}
	for _, key := range made {
		if key.Package == word {
			return key, nil
		}
	}
	folder := path.Clean(strings.TrimPrefix(word, "./"))
	owner, owned := modules.Of(scope.found, folder)
	if owned {
		within := strings.TrimPrefix(strings.TrimPrefix(folder,
			owner.Rel), "/")
		if owner.Rel == modules.Root {
			within = folder
		}
		if key, err := keyNamed(made, owner.Path, within); err == nil {
			return key, nil
		}
	}
	return keys.Key{}, fmt.Errorf("reach: %s is not a package of any "+
		"module here that has tests", word)
}
