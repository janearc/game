package modules

// the ignore rules of a search for modules: what git ignores is no
// module, and the search does not go into it, so it reads none of a
// big ignored tree and stops at none it cannot read.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// the shape of a rules file's lines.
const (
	// gitignoreFile is a directory's own rules, for what is below it.
	gitignoreFile = ".gitignore"
	// commentMark starts a line of a rules file that is no rule.
	commentMark = "#"
	// insideMark ends a pattern that takes everything inside a
	// directory, and not the directory itself.
	insideMark = "/**"
)

// rule is one pattern of a rules file, and whether it ends in /**.
type rule struct {
	pattern gitignore.Pattern
	inside  bool
}

// ignores is the ignore rules of the git tree a search is in, heard so
// far: the top of the tree, the search's root as the path from that
// top, the rules, the least weighty first, and the directories that
// hold a tracked file. nil is a search where nothing is ignored.
type ignores struct {
	top     string
	below   []string
	rules   []rule
	tracked map[string]bool
}

// ignoresOf is the rules for a search from root, with those above it
// heard; root's own and those below it are heard as the walk enters
// them. nil outside a git tree, and when its index cannot be read, as
// what is tracked cannot then be told.
func ignoresOf(root string) *ignores {
	whole, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	top, found := gitTop(whole)
	if !found {
		return nil
	}
	tracked, err := trackedDirs(top)
	if err != nil {
		sayOnce(top, err)
		return nil
	}
	heard := &ignores{top: top, tracked: tracked}
	// whole is at or below top, so Rel can say it.
	rel, _ := filepath.Rel(top, whole)
	if rel != Root {
		heard.below = strings.Split(filepath.ToSlash(rel), "/")
	}
	heard.hearAbove()
	return heard
}

// said is where the search says what it could not do: standard error,
// as no caller is asked to carry it.
var said io.Writer = os.Stderr

// saidFor is the trees the search has already said it cannot read the
// ignore rules of, so each is said once a run.
var saidFor sync.Map

// sayOnce says, once for the tree at top, that its ignore rules cannot
// be read and why, and that every directory is searched.
func sayOnce(top string, err error) {
	if _, before := saidFor.LoadOrStore(top, true); before {
		return
	}
	fmt.Fprintf(said, "modules: cannot read git's ignore rules for %s "+
		"(go-git: %v); every directory is searched\n", top, err)
}

// hearAbove adds the rules at git's ranks, the least weighty first: the
// user's excludes, the repository's info/exclude, then each .gitignore
// from the top of the tree down to the parent of the search's root.
func (heard *ignores) hearAbove() {
	heard.read(userExcludes(heard.top), nil)
	shared := append([]string{commonDir(heard.top)}, excludeFile...)
	heard.read(filepath.Join(shared...), nil)
	for depth := range heard.below {
		heard.hear(heard.below[:depth])
	}
}

// ignored is whether git ignores the directory rel, given from the root
// of the search: it holds no tracked file, and the weightiest rule that
// speaks of it, the last, excludes it.
func (heard *ignores) ignored(rel string) bool {
	if heard == nil {
		return false
	}
	at := heard.from(rel)
	if heard.tracked[strings.Join(at, "/")] {
		return false
	}
	for _, each := range slices.Backward(heard.rules) {
		said := each.pattern.Match(at, true)
		if said == gitignore.NoMatch || each.itselfOnly(at) {
			continue
		}
		return said == gitignore.Exclude
	}
	return false
}

// itselfOnly is whether a rule ending in /** matched the directory at
// itself, which git's does not and go-git's matcher does. what is
// inside the directory it names is matched with its parent too; the
// directory itself is not, as its parent is outside.
func (each rule) itselfOnly(at []string) bool {
	if !each.inside || len(at) == 0 {
		return false
	}
	parent := at[:len(at)-1]
	return each.pattern.Match(parent, true) == gitignore.NoMatch
}

// hearAt adds the rules of the .gitignore in the directory rel, given
// from the root of the search.
func (heard *ignores) hearAt(rel string) {
	if heard == nil {
		return
	}
	heard.hear(heard.from(rel))
}

// from is a directory, given from the root of the search, as the path
// from the top of the tree.
func (heard *ignores) from(rel string) []string {
	at := slices.Clone(heard.below)
	if rel == Root {
		return at
	}
	return append(at, strings.Split(filepath.ToSlash(rel), "/")...)
}

// hear adds the rules of the .gitignore in the directory domain names,
// from the top of the tree.
func (heard *ignores) hear(domain []string) {
	where := append([]string{heard.top}, domain...)
	heard.read(filepath.Join(append(where, gitignoreFile)...), domain)
}

// read adds the rules of a rules file, each ruling below domain. a file
// that cannot be read adds none, as git reads it.
func (heard *ignores) read(file string, domain []string) {
	body, err := os.ReadFile(file)
	if err != nil {
		return
	}
	for line := range strings.Lines(string(body)) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, commentMark) ||
			strings.TrimSpace(line) == "" {
			continue
		}
		heard.rules = append(heard.rules, rule{
			pattern: gitignore.ParsePattern(line, domain),
			inside:  strings.HasSuffix(strings.TrimSpace(line), insideMark),
		})
	}
}
