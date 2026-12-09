package fingerprint

import (
	"path"
	"strings"

	"github.com/janearc/game/internal/modules"
)

// the words go test begins a package's line with.
const (
	saidOK   = "ok"
	saidFail = "FAIL"
)

// resultFields is how many tab separated fields of a go test line the
// results read: the word, the package and how long it took.
const resultFields = 3

// ParseResults reads what go test said into a result for each package of
// the module it names: a line that begins ok or FAIL, then the import
// path and how long it took, split by tabs. a line for a package outside
// the module, and every other line, is not a result.
func ParseResults(said, module string) []Result {
	return parseResults(said, func(importPath string) (string, bool) {
		return dirOf(importPath, module)
	})
}

// ParseResultsIn is ParseResults over every module of a repository, each
// result's directory named from the repository root by the module that
// holds its package. a package no module holds is not a result.
func ParseResultsIn(said string, found []modules.Module) []Result {
	return parseResults(said, func(importPath string) (string, bool) {
		return dirIn(importPath, found)
	})
}

// parseResults reads what go test said, each package's directory as
// named says it, and a package it does not name is no result.
func parseResults(said string,
	named func(importPath string) (string, bool)) []Result {
	var results []Result
	for _, line := range strings.Split(said, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < resultFields {
			continue
		}
		word := strings.TrimSpace(fields[0])
		dir, within := named(strings.TrimSpace(fields[1]))
		if !within || (word != saidOK && word != saidFail) {
			continue
		}
		results = append(results, Result{Dir: dir, Passed: word == saidOK,
			Took: strings.TrimSpace(fields[2])})
	}
	return results
}

// dirOf is the directory of an import path under the module, "." for the
// module's own, and false for a path that is not in it.
func dirOf(importPath, module string) (string, bool) {
	if importPath == module {
		return ".", true
	}
	return strings.CutPrefix(importPath, module+"/")
}

// DirOfFile is the directory under the module of a file the cover
// profile names by import path, and false for one outside the module.
func DirOfFile(file, module string) (string, bool) {
	at := strings.LastIndex(file, "/")
	if at < 0 {
		return "", false
	}
	return dirOf(file[:at], module)
}

// DirOfFileIn is the directory from the repository root of a file the
// cover profile names by import path, held by the module of the longest
// path that holds it, and false for a file no module holds.
func DirOfFileIn(file string, found []modules.Module) (string, bool) {
	at := strings.LastIndex(file, "/")
	if at < 0 {
		return "", false
	}
	return dirIn(file[:at], found)
}

// dirIn is the directory from the repository root of an import path,
// by the module that holds it, and false for a path no module holds.
func dirIn(importPath string, found []modules.Module) (string, bool) {
	owner, rest, owned := modules.OfPath(found, importPath)
	if !owned {
		return "", false
	}
	return path.Join(owner.Rel, rest), true
}
