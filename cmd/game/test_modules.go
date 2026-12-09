package main

// the modules check tests: the root's own and every module nested below
// it, each run in its own directory, as go will not test one module from
// another's.

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/modules"
)

// modulesUnder is the modules a run tests: those given, or else every
// module under dir, and the root alone when there is none, as a tree
// with no go.mod was always run.
func modulesUnder(dir string, given []modules.Module) ([]modules.Module,
	error) {
	if given != nil {
		return given, nil
	}
	found, err := modules.Find(dir)
	if err != nil {
		return nil, err
	}
	if count.None(len(found)) {
		return []modules.Module{{Rel: modules.Root}}, nil
	}
	return found, nil
}

// nestedOf is the directories of the modules below the root, in order.
func nestedOf(found []modules.Module) []string {
	var nested []string
	for _, module := range found {
		if module.Rel != modules.Root {
			nested = append(nested, module.Rel)
		}
	}
	return nested
}

// slugWriter is how a module's directory is put in a file name: each
// slash a dash, and the dash and underscore it already had escaped by an
// underscore. no token begins another, so no two directories make one
// name, and a directory of neither keeps the name it always had.
var slugWriter = strings.NewReplacer("_", "__", "-", "_-", "/", "-")

// moduleSlug is a module's directory as it is put in a file name.
func moduleSlug(rel string) string {
	return slugWriter.Replace(rel)
}

// groupsOf is the groups of every module the run tests, the root's
// first, each module's rapid group then its plain. a module whose
// packages cannot be listed is named; every module is listed, and every
// failure returned.
func groupsOf(dir string, cfg config.Config, by runner,
	run testRun) ([]testGroup, error) {
	found, err := modulesUnder(dir, run.modules)
	top, absErr := filepath.Abs(dir)
	if err = errors.Join(err, absErr); err != nil {
		return nil, err
	}
	var groups []testGroup
	var failures []error
	for _, module := range found {
		made, err := groupsAt(dir, top, module, cfg, by, run)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		groups = append(groups, made...)
	}
	return groups, joined(failures)
}

// groupsAt is one module's groups, listed by the run's lister, or the
// ordinary way without one: the root's at dir, as they always were, and
// a nested module's at its directory under top.
func groupsAt(dir, top string, module modules.Module, cfg config.Config,
	by runner, run testRun) ([]testGroup, error) {
	list, at, rel := lister(testable), dir, ""
	if module.Rel != modules.Root {
		at, rel = filepath.Join(top, filepath.FromSlash(module.Rel)),
			module.Rel
	}
	if run.listed != nil {
		list = run.listed
	}
	plain, rapid, err := list(at, count.Positive(cfg.RapidChecks()), by)
	if err != nil {
		return nil, inModule(rel, err)
	}
	return []testGroup{
		{name: "rapid", packages: rapid, checks: cfg.RapidChecks(),
			timeout: cfg.Timeout(), module: rel, dir: at, top: top},
		{name: "plain", packages: plain, timeout: cfg.Timeout(),
			module: rel, dir: at, top: top},
	}, nil
}

// joined is no error for none, the one for one, and all of them for more.
func joined(failures []error) error {
	if count.None(len(failures)) {
		return nil
	}
	if len(failures) == count.One {
		return failures[count.First]
	}
	return errors.Join(failures...)
}
