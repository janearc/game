package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/janearc/game/internal/modules"
)

// commandDir is the directory a module keeps its commands in.
const commandDir = "cmd"

// errCommandClash is two modules giving one command name.
var errCommandClash = errors.New("two modules build one command")

// command is one main package game builds into the root's bin/.
type command struct {
	// Module is the module the command is built in.
	Module modules.Module
	// Name is the program's name, the one bin/ holds it under.
	Name string
	// Package is what go build is given, in the module's directory.
	Package string
}

// dir is the directory go builds the command from, under root.
func (each command) dir(root string) string {
	return filepath.Join(root, filepath.FromSlash(each.Module.Rel))
}

// program is the command's file in bin/, relative to root.
func (each command) program() string {
	return filepath.Join("bin", each.Name)
}

// output is what go build is given for -o. The root's own commands keep
// the relative path they always had; another module builds from its own
// directory, so it is given the absolute one under root's bin/.
func (each command) output(root string) string {
	if each.Module.Rel == modules.Root {
		return each.program()
	}
	return filepath.Join(root, each.program())
}

// commandsOf lists every command under root: each <module>/cmd/<name>
// that is not itself a module, and each module whose own directory is
// cmd/<name>, built as ".". A root with no go.mod is still the root
// module. Two modules giving one name is an error naming both.
func commandsOf(root string) ([]command, error) {
	found, err := modules.Find(root)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 || found[0].Rel != modules.Root {
		found = append([]modules.Module{{Rel: modules.Root}}, found...)
	}
	var listed []command
	for _, module := range found {
		listed = append(listed, commandsIn(root, module)...)
		if name, own := ownCommand(module); own {
			listed = append(listed, command{module, name, "."})
		}
	}
	return listed, unclashed(listed)
}

// commandsIn is the commands of module that are plain directories of
// its cmd/, in directory order.
func commandsIn(root string, module modules.Module) []command {
	where := filepath.Join(root, filepath.FromSlash(module.Rel), commandDir)
	entries, err := os.ReadDir(where)
	if err != nil {
		return nil
	}
	var listed []command
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		own := filepath.Join(where, entry.Name(), "go.mod")
		if _, err := os.Stat(own); err == nil {
			continue
		}
		listed = append(listed, command{module, entry.Name(),
			"./" + commandDir + "/" + entry.Name()})
	}
	return listed
}

// ownCommand is whether module is a directory cmd/<name>, and the name.
func ownCommand(module modules.Module) (string, bool) {
	parent := path.Base(path.Dir(module.Rel))
	return path.Base(module.Rel), module.Rel != modules.Root &&
		parent == commandDir
}

// unclashed is an error naming both modules when one name is built twice.
func unclashed(listed []command) error {
	owner := map[string]modules.Module{}
	for _, each := range listed {
		other, taken := owner[each.Name]
		if taken {
			return fmt.Errorf("%w: %q is built by %s and by %s",
				errCommandClash, each.Name, other.Rel, each.Module.Rel)
		}
		owner[each.Name] = each.Module
	}
	return nil
}

// commandsToBuild is commandsOf, or the refusal said, with its start
// (said is "" or "aslr go: "), when root has none and no cmd/ to read.
func commandsToBuild(root, said string) ([]command, error) {
	listed, err := commandsOf(root)
	if err != nil {
		return nil, err
	}
	if len(listed) == 0 {
		if _, err := os.ReadDir(filepath.Join(root, commandDir)); err != nil {
			return nil, fmt.Errorf("%sno cmd/ directory to build", said)
		}
	}
	return listed, nil
}

// errCommandsUnknown is a tree whose commands cannot be listed, so a
// gate cannot tell whether it has binaries to build.
var errCommandsUnknown = errors.New("cannot tell whether there are " +
	"binaries to build")

// hasCommands is whether a release has binaries to build: a cmd/ at the
// root, or a command in any module. A clash counts, so the build says
// it. Modules that cannot be listed are the error, naming why, and
// never none.
func hasCommands(root string) (bool, error) {
	if st, err := os.Stat(filepath.Join(root, commandDir)); err == nil &&
		st.IsDir() {
		return true, nil
	}
	listed, err := commandsOf(root)
	if errors.Is(err, errCommandClash) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("%w: %w", errCommandsUnknown, err)
	}
	return len(listed) > 0, nil
}
