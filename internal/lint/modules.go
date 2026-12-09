package lint

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/janearc/game/internal/modules"
)

// group is the staticcheck patterns for one module, read from that
// module's own directory.
type group struct {
	module   modules.Module
	patterns []string
}

// wholeModules is a group for each module of the tree at dir, each read
// whole. a tree with no go.mod is one group at its root, as staticcheck
// has always read it, and so is one whose go.mod cannot be read: it is
// staticcheck's to say what is wrong, as a finding.
func wholeModules(dir string) []group {
	found := modulesOf(dir)
	if len(found) == 0 {
		found = []modules.Module{{Rel: modules.Root}}
	}
	out := make([]group, len(found))
	for at, module := range found {
		out[at] = group{module: module, patterns: []string{wholeTree}}
	}
	return out
}

// modulesOf is the modules of the tree at dir, or none when they cannot
// be listed, as when a go.mod cannot be read. none reads as a tree with
// no go.mod, which staticcheck is run on at its root.
func modulesOf(dir string) []modules.Module {
	found, err := modules.Find(dir)
	if err != nil {
		return nil
	}
	return found
}

// changedModules is a group for each module that holds a changed go
// file, with the patterns of the packages of those files, written from
// the module's own directory. a file in no module is left out, as a
// directory the go tool does not enter is.
//
// a tree with no go.mod, or whose modules cannot be listed, is one group
// at its root.
func changedModules(dir string, files []string) []group {
	found := modulesOf(dir)
	if len(found) == 0 {
		return []group{{module: modules.Module{Rel: modules.Root},
			patterns: packagesOf(files)}}
	}
	var out []group
	for _, module := range found {
		own := ownedBy(found, module, files)
		if patterns := packagesOf(own); len(patterns) > 0 {
			out = append(out, group{module: module, patterns: patterns})
		}
	}
	return out
}

// ownedBy is the files the module owns, each from the module's own
// directory.
func ownedBy(all []modules.Module, module modules.Module,
	files []string) []string {
	var out []string
	for _, file := range files {
		owner, found := modules.Of(all, path.Dir(file))
		if !found || owner.Rel != module.Rel {
			continue
		}
		out = append(out, strings.TrimPrefix(file, module.Rel+"/"))
	}
	return out
}

// staticchecks runs staticcheck for each group from its module's
// directory, and says each finding's file from the tree's root, so the
// skip and allow lines and the scope of a person below the root read it
// as they read the files'.
func staticchecks(dir string, groups []group) []Finding {
	var out []Finding
	for _, one := range groups {
		where := filepath.Join(dir, filepath.FromSlash(one.module.Rel))
		found := staticcheck(where, one.patterns...)
		out = append(out, reroot(found, one.module.Rel)...)
	}
	return out
}

// Under is the finding with its file said from the directory above the
// one it was found in, given as the directory's path from there.
func (found Finding) Under(rel string) Finding {
	found.file = path.Join(rel, found.file)
	return found
}

// Said is the finding saying it was found in the module in the
// directory rel from the root.
func (found Finding) Said(rel string) Finding {
	found.text = "in " + rel + ": " + found.text
	return found
}

// reroot is the findings with each file staticcheck named written from
// the tree's root, given the module's directory from the root. a finding
// that names no file says the module it was found in. any in the root's
// module is as it was.
func reroot(found []Finding, rel string) []Finding {
	if rel == modules.Root {
		return found
	}
	out := make([]Finding, len(found))
	for at, one := range found {
		switch {
		case one.file != "staticcheck":
		case finding.MatchString(one.text):
			one.text = rel + "/" + strings.TrimPrefix(one.text, "./")
		default:
			one = one.Said(rel)
		}
		out[at] = one
	}
	return out
}
