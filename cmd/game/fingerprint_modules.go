package main

// the fingerprint of a repository of more than one module names each
// package and file from the repository root, by the module of the
// longest path that holds it; a repository of one module names them under
// its one path, as it always has.

import (
	"errors"
	"fmt"

	"github.com/janearc/game/internal/fingerprint"
	"github.com/janearc/game/internal/modules"
)

// errInNoModule is a profile naming a file no module of the repository
// holds: what it measured cannot be put under a directory.
var errInNoModule = errors.New("fingerprint: the profile names a file " +
	"in no module of the repository")

// sealedModules is the modules a fingerprint of the repository at dir
// names packages and files by: every module when there are nested ones,
// nil for one module.
func sealedModules(dir string) ([]modules.Module, error) {
	found, err := modulesUnder(dir, nil)
	if err != nil {
		return nil, err
	}
	return withNested(found), nil
}

// coveredDir is the directory of a file the profile names: under module
// when found is nil, from the repository root by the module that holds
// it otherwise. a file the module or no module holds is an error.
func coveredDir(file, module string, found []modules.Module) (string,
	error) {
	if found == nil {
		at, within := fingerprint.DirOfFile(file, module)
		if !within {
			return "", fmt.Errorf("fingerprint: the profile names %s, "+
				"which is not in module %s", file, module)
		}
		return at, nil
	}
	at, within := fingerprint.DirOfFileIn(file, found)
	if !within {
		return "", fmt.Errorf("%w: %s", errInNoModule, file)
	}
	return at, nil
}

// heardResults is what go test said, read as coveredDir names packages.
func heardResults(said, module string,
	found []modules.Module) []fingerprint.Result {
	if found == nil {
		return fingerprint.ParseResults(said, module)
	}
	return fingerprint.ParseResultsIn(said, found)
}
