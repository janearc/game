package lint

import "strings"

// wholeScope is the scope of a person at the repository root, which
// keeps every finding.
const wholeScope = "."

// Within is whether a finding belongs to a directory of the repository,
// given from the root and slash separated. A finding in a file is within
// the directory that holds the file.
//
// staticcheck's findings are all filed under staticcheck, and say their
// file at the start of the text; one that says none, because staticcheck
// failed to run, is within every directory, as it spoils the lot.
func (found Finding) Within(scope string) bool {
	if scope == wholeScope {
		return true
	}
	file := found.file
	if file == "staticcheck" && finding.MatchString(found.text) {
		file, _, _ = strings.Cut(found.text, ":")
	} else if file == "staticcheck" {
		return true
	}
	return file == scope || strings.HasPrefix(file, scope+"/")
}

// InScope is the findings within a directory of the repository, in their
// order.
func InScope(found []Finding, scope string) []Finding {
	if scope == wholeScope {
		return found
	}
	var kept []Finding
	for _, one := range found {
		if one.Within(scope) {
			kept = append(kept, one)
		}
	}
	return kept
}
