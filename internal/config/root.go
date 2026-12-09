package config

import (
	"os"
	"path/filepath"
	"strings"
)

// dotGame is the repository's one-file settings, beside Game5.
const dotGame = ".game"

// dotGit is what marks the top of a git tree: a directory, or in a linked
// worktree a file.
const dotGit = ".git"

// WholeTree is the scope of a person standing at the root.
const WholeTree = "."

// Root is the repository root for a person standing in dir: the nearest
// directory, dir itself included, holding .game5 or .game.
//
// The search stops at the git toplevel and never reads above it. When
// there is none, or dir is in no git tree, the root is dir.
func Root(dir string) string {
	top, inTree := toplevel(dir)
	if !inTree {
		return dir
	}
	for here := dir; ; here = filepath.Dir(here) {
		if holdsSettings(here) {
			return here
		}
		if here == top {
			return dir
		}
	}
}

// toplevel is the nearest directory from dir up that holds .git, and
// whether there is one.
func toplevel(dir string) (string, bool) {
	for here := dir; ; here = filepath.Dir(here) {
		if exists(filepath.Join(here, dotGit)) {
			return here, true
		}
		if here == filepath.Dir(here) {
			return "", false
		}
	}
}

// holdsSettings is whether a directory has .game5 or .game.
func holdsSettings(dir string) bool {
	return exists(filepath.Join(dir, Game5)) ||
		exists(filepath.Join(dir, dotGame))
}

// exists is whether a path is there, of any kind.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// ScopeOf is where dir is from root, slash separated: WholeTree at the
// root itself, and the directory's name from the root below it. A dir
// outside root is the whole tree.
func ScopeOf(root, dir string) string {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == WholeTree || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return WholeTree
	}
	return filepath.ToSlash(rel)
}

// Scoped is the config for a person standing in a directory below the
// root: the settings are the root's, and Scope is where they stood.
func (cfg Config) Scoped(scope string) Config {
	cfg.scope = scope
	return cfg
}

// Scope is the repository-relative directory the person stood in, which
// is WholeTree at the root, and for a config never given one.
func (cfg Config) Scope() string {
	if cfg.scope == "" {
		return WholeTree
	}
	return cfg.scope
}
