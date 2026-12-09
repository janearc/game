package main

// keying a repository of modules when one module cannot be keyed. the
// others are keyed and said as ever; the one is said by name, with go's
// reason, and its packages are run whole and filed under no key. a
// repository of one module is keyed, and fails, as it always did.

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/modules"
)

// keyedModule is one module's keying: its keys, or why it has none.
type keyedModule struct {
	module modules.Module
	made   []keys.Key
	err    error
}

// keysEach keys each module found under dir, go asked in the module's
// directory and every file read and named from dir, so what a module
// links from the rest of the repository is seen. a repository of one
// module is keyed at dir alone, as testKeys does.
func keysEach(dir string, found []modules.Module, cfg config.Config,
	by runner, measured bool) []keyedModule {
	if withNested(found) == nil {
		made, err := testKeys(dir, cfg, by, measured)
		return []keyedModule{{module: modules.Module{Rel: modules.Root},
			made: made, err: err}}
	}
	each := make([]keyedModule, 0, len(found))
	for _, module := range found {
		made, err := keys.ForIn(os.DirFS(dir), dir, by.keyLister(),
			moduleDir(dir, module), testsAsked(cfg, measured))
		each = append(each, keyedModule{module: module, made: made,
			err: err})
	}
	return each
}

// keyedSome is the keys of every module that could be keyed under dir,
// and the modules that could not. a repository of one module that cannot
// be keyed is the error, as it always was.
func keyedSome(dir string, found []modules.Module, cfg config.Config,
	by runner, measured bool) ([]keys.Key, []keyedModule, error) {
	each := keysEach(dir, found, cfg, by, measured)
	if withNested(found) == nil {
		return each[0].made, nil, each[0].err
	}
	var made []keys.Key
	var failed []keyedModule
	for _, one := range each {
		if one.err != nil {
			failed = append(failed, one)
			continue
		}
		made = append(made, one.made...)
	}
	return made, failed, nil
}

// firstLine is the first line of what an error says.
func firstLine(err error) string {
	first, _, _ := strings.Cut(err.Error(), "\n")
	return first
}

// cannotBeKeyed is the words that begin a state or a line that says a
// module could not be keyed.
const cannotBeKeyed = "cannot be keyed: "

// sayUnkeyed says on errs, once for each, the modules that could not be
// keyed: they are run whole and nothing of them is filed.
func sayUnkeyed(errs io.Writer, failed []keyedModule) {
	for _, one := range failed {
		fmt.Fprintf(errs, "check: module %s %s%s; it is run whole, "+
			"and nothing of it is filed\n", one.module.Rel, cannotBeKeyed,
			firstLine(one.err))
	}
}

// unkeyedLines is a status line for each module that could not be
// keyed: the module's directory, and go's reason as its state.
func unkeyedLines(failed []keyedModule) []statusLine {
	lines := make([]statusLine, 0, len(failed))
	for _, one := range failed {
		lines = append(lines, statusLine{label: one.module.Rel,
			unkeyed: firstLine(one.err)})
	}
	return lines
}

// moduleList is the modules at the directories given, from the
// repository root, which is all mutants knows of them.
func moduleList(dirs []string) []modules.Module {
	list := make([]modules.Module, 0, len(dirs))
	for _, rel := range dirs {
		list = append(list, modules.Module{Rel: rel})
	}
	return list
}

// named is the line's package as status says it: a module that could
// not be keyed by its directory.
func (line statusLine) named(name packageNamer) string {
	if line.unkeyed != "" {
		return line.label
	}
	return name(line.key.Package)
}
