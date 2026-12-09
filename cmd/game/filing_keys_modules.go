package main

// the keys of a repository of more than one module. go is asked in each
// module's directory, as it lists one module at a time; files are read
// from the root. keys are kept together by import path, which no two
// modules share. one module is keyed as it always was, at its root.

import (
	"io"
	"path"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/modules"
)

// withNested is the modules found when there is one below the root, and
// nil for a repository of one module, which is keyed and named as it
// always was.
func withNested(found []modules.Module) []modules.Module {
	if count.None(len(nestedOf(found))) {
		return nil
	}
	return found
}

// keysAcross is the key of every package that has tests of each module
// found under dir, go asked in each module's directory and every file
// read and named from dir, so what a module links from the rest of the
// repository is seen. a repository of one module is keyed at dir alone.
//
// a module that cannot be keyed is an error naming it, after the others.
func keysAcross(dir string, found []modules.Module, cfg config.Config,
	by runner, measured bool) ([]keys.Key, error) {
	made, failed, err := keyedSome(dir, found, cfg, by, measured)
	if err != nil {
		return made, err
	}
	var failures []error
	for _, one := range failed {
		failures = append(failures, inModule(one.module.Rel, one.err))
	}
	return made, joined(failures)
}

// beforeTestsOf keys the packages of every module found for filing,
// before the tests run, as beforeTests keys one module's; the keys after
// the tests are made across the same modules.
//
// a module that cannot be keyed is said once and left out: its packages
// have no key, so they are never skipped as current and never filed, and
// the others are keyed as ever.
func beforeTestsOf(dir string, found []modules.Module, cfg config.Config,
	by runner, measured bool, errs io.Writer) *filing {
	keyAll := func() ([]keys.Key, error) {
		made, _, err := keyedSome(dir, found, cfg, by, measured)
		return made, err
	}
	pending := &filing{dir: dir, keyed: map[string]keys.Key{},
		again: keyAll}
	made, failed, err := keyedSome(dir, found, cfg, by, measured)
	pending.unkeyed = failed
	sayUnkeyed(errs, failed)
	if err == nil {
		asking := by.keyLister()
		pending.goVersion, err = asking.GoVersion(dir)
	}
	if err != nil {
		notFiled(errs, err)
		return pending
	}
	for _, key := range made {
		pending.keyed[key.Package] = key
	}
	return pending
}

// packageNamer is how check, status and fingerprint name a package.
type packageNamer func(importPath string) string

// namedUnder names a package by its path under the one module, as a
// repository of one module always has.
func namedUnder(module string) packageNamer {
	return func(importPath string) string {
		return shortName(module, importPath)
	}
}

// namedIn names a package by its directory from the repository root, by
// the module that holds it, so packages of two modules are told apart.
// one no module holds is named by its whole path.
func namedIn(found []modules.Module) packageNamer {
	return func(importPath string) string {
		owner, rest, owned := modules.OfPath(found, importPath)
		if !owned {
			return importPath
		}
		return path.Join(owner.Rel, rest)
	}
}

// namerOf is how the packages of the repository at dir are named: under
// its module for one module, from the root for nested ones.
func namerOf(dir string, found []modules.Module) packageNamer {
	if nested := withNested(found); nested != nil {
		return namedIn(nested)
	}
	return namedUnder(config.Module(dir))
}
