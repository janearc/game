package fingerprint

import (
	"strings"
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
	var results []Result
	for _, line := range strings.Split(said, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < resultFields {
			continue
		}
		word := strings.TrimSpace(fields[0])
		dir, within := dirOf(strings.TrimSpace(fields[1]), module)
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
