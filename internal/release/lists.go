package release

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// workingNames are the names a project keeps its working lists under.
// A release never carries one: the list stays on the road. No .game line
// is needed and none turns the rule off.
var workingNames = map[string]bool{"todo": true, "remaining": true}

// workingList is whether a file is a working list: its name, less one
// extension and in any case, is todo or remaining. TODO, TODO.md and
// Remaining.txt are; TODO-list.md, todos.go and todo.md.bak are not.
func workingList(file string) bool {
	base := path.Base(file)
	stem := strings.TrimSuffix(base, path.Ext(base))
	return workingNames[strings.ToLower(stem)]
}

// listsIn is the working lists among the files git lists with args. env
// points git at a scratch index, or is nil. The paths come back sorted.
func listsIn(here repo.Repo, env []string, args ...string) ([]string, error) {
	out, err := here.GitEnv(env, args...)
	if err != nil {
		return nil, fmt.Errorf("the files of this release: %w", err)
	}
	var found []string
	for _, file := range strings.Split(out, "\x00") {
		if file != "" && workingList(file) {
			found = append(found, file)
		}
	}
	sort.Strings(found)
	return found, nil
}

// literally is paths as git pathspecs that match only themselves, so a
// directory called * is not a wildcard.
func literally(paths []string) []string {
	made := make([]string, count.Nothing, len(paths))
	for _, each := range paths {
		made = append(made, ":(literal)"+each)
	}
	return made
}

// leftOut is the pathspecs a release at HEAD leaves out: the omit lines
// and then every working list, and those lists by name.
func leftOut(
	here repo.Repo, omit []string, revision string,
) (spec, lists []string, err error) {
	lists, err = listsIn(here, nil, "ls-tree", "-r", "-z", "--name-only",
		revision)
	if err != nil {
		return nil, nil, err
	}
	spec = append(spec, omit...)
	spec = append(spec, literally(lists)...)
	return spec, lists, nil
}

// dropLists takes every working list out of the index env names.
func dropLists(here repo.Repo, env []string) error {
	lists, err := listsIn(here, env, "ls-files", "-z")
	if err != nil || count.None(len(lists)) {
		return err
	}
	args := append([]string{
		"rm", "--cached", "-q", "--ignore-unmatch", "--",
	}, literally(lists)...)
	if _, err := here.GitEnv(env, args...); err != nil {
		return fmt.Errorf("the working lists: %w", err)
	}
	return nil
}
