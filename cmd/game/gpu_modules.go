package main

import (
	"strings"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/modules"
)

// wildcard is the end of a package pattern that takes in everything
// below a directory.
const wildcard = "..."

// reachedGPU is whether the packages, in any module of the tree at dir,
// take in a package the gpu patterns name in any module. the patterns
// are given from the root of the tree. a module that cannot be listed
// is an error.
//
// no packages is the package in dir, as go test reads none.
func reachedGPU(dir string, gpu, packages []string) (bool, error) {
	mods, err := modulesToCheck(dir)
	if err != nil {
		return false, err
	}
	if count.None(len(packages)) {
		packages = []string{modules.Root}
	}
	drivers := map[string]bool{}
	for _, module := range mods {
		own := gpuPatternsOf(mods, module, gpu)
		if len(own) == 0 {
			continue
		}
		driving, err := listed(moduleDir(dir, module), own)
		if err != nil {
			return false, err
		}
		for _, pkg := range driving {
			drivers[pkg] = true
		}
	}
	for _, module := range mods {
		own := packagesOfModule(mods, module, packages)
		if len(own) == 0 {
			continue
		}
		asked := append([]string{"-deps", "-test"}, own...)
		reached, err := listed(moduleDir(dir, module), asked)
		if err != nil {
			return false, err
		}
		for _, pkg := range reached {
			if drivers[pkg] {
				return true, nil
			}
		}
	}
	return false, nil
}

// gpuPatternsOf is the gpu patterns, given from the root of the tree,
// that a module can list, written from the module's own directory. a
// pattern that is not a directory, an import path, is the first
// module's, which is the root's when there is one.
func gpuPatternsOf(mods []modules.Module, module modules.Module,
	gpu []string) []string {
	var out []string
	for _, pattern := range gpu {
		if !strings.HasPrefix(pattern, "./") && pattern != modules.Root {
			if module.Rel == mods[0].Rel {
				out = append(out, pattern)
			}
			continue
		}
		if own, ok := patternIn(mods, module, pattern); ok {
			out = append(out, own)
		}
	}
	return out
}

// packagesOfModule is the package arguments of a test run, given from
// the root of the tree, that go the module's way, written from the
// module's own directory.
//
// a directory pattern goes where patternIn sends it. an import path
// goes to the module whose path is its longest prefix, or the first
// module when none is.
func packagesOfModule(mods []modules.Module, module modules.Module,
	packages []string) []string {
	var out []string
	for _, word := range packages {
		if strings.HasPrefix(word, "./") || word == modules.Root {
			if own, ok := patternIn(mods, module, word); ok {
				out = append(out, own)
			}
			continue
		}
		if importOwner(mods, word).Rel == module.Rel {
			out = append(out, word)
		}
	}
	return out
}

// importOwner is the module whose path is the longest prefix of an
// import path, or the first module when none is.
func importOwner(mods []modules.Module, word string) modules.Module {
	owner := mods[0]
	longest := -1
	for _, module := range mods {
		prefixes := word == module.Path ||
			strings.HasPrefix(word, module.Path+"/")
		if prefixes && len(module.Path) > longest {
			owner, longest = module, len(module.Path)
		}
	}
	return owner
}

// patternIn is a directory pattern, given from the root of the tree, as
// the module reads it from its own directory; false when the pattern
// names nothing in the module.
func patternIn(mods []modules.Module, module modules.Module,
	pattern string) (string, bool) {
	tail := strings.TrimPrefix(pattern, "./")
	wild := strings.HasSuffix(tail, wildcard)
	dir := strings.TrimSuffix(strings.TrimSuffix(tail, wildcard), "/")
	if dir == "" {
		dir = modules.Root
	}
	if module.Rel == modules.Root {
		owner, _ := modules.Of(mods, dir)
		return pattern, owner.Rel == modules.Root
	}
	if dir == module.Rel || strings.HasPrefix(dir, module.Rel+"/") {
		rest := strings.TrimPrefix(strings.TrimPrefix(dir, module.Rel), "/")
		return below(rest, wild), true
	}
	covers := dir == modules.Root || strings.HasPrefix(module.Rel, dir+"/")
	return "./" + wildcard, wild && covers
}

// below is the pattern for a directory below a module, given from the
// module's directory, with its wildcard when it has one.
func below(rest string, wild bool) string {
	switch {
	case rest == "" && wild:
		return "./" + wildcard
	case rest == "":
		return modules.Root
	case wild:
		return "./" + rest + "/" + wildcard
	}
	return "./" + rest
}
