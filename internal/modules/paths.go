package modules

import "strings"

// OfPath is the module that holds an import path, or a file named by
// one as a cover profile names it, and the rest of the path within it:
// "." for the module's own path. It is false when no module holds it.
//
// The module with the longest path that holds it wins, as go decides, so
// a nested module whose path extends the root's holds its own packages.
// A module whose go.mod names no path holds nothing here.
func OfPath(mods []Module, importPath string) (Module, string, bool) {
	var owner Module
	var rest string
	owned := false
	for _, module := range mods {
		within, holds := pathWithin(module.Path, importPath)
		longer := !owned || len(module.Path) > len(owner.Path)
		if module.Path != "" && holds && longer {
			owner, rest, owned = module, within, true
		}
	}
	return owner, rest, owned
}

// pathWithin is the rest of importPath under the module path, "." for
// the path itself, and whether the module path holds it at all. Paths
// are whole elements: example.com/m does not hold example.com/mx.
func pathWithin(modulePath, importPath string) (string, bool) {
	if importPath == modulePath {
		return Root, true
	}
	return strings.CutPrefix(importPath, modulePath+"/")
}
