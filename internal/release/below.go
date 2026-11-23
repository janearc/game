package release

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// gameFile is the name of the file a folder's settings are in.
const gameFile = ".game"

// top is the folder of HEAD's own .game, as path.Dir says it.
const top = "."

// Unread is a nested setting a release would never act on, since it
// reads only the top's .game and .game5.
type Unread struct {
	file string // the nested settings file, as HEAD names it
	said string // the line as that file says it: omit reports
	want string // the line the top's settings would say
}

// File is the nested settings file that says the line.
func (line Unread) File() string { return line.file }

// String is the line, where it is said, and what to say at the top.
func (line Unread) String() string {
	return fmt.Sprintf("%s: %s: a release reads only the top's .game "+
		"and .game5; say there: %s", line.file, line.said, line.want)
}

// Below is every uncovered omit, exclude and sweep allow setting in a
// nested .game or .game5 held by HEAD. A release refuses each.
//
// Settings in a folder the release omits are not read: nothing beside
// them ships. The listing is asked for untrimmed, so a name that begins with
// a space keeps it.
func Below(here repo.Repo, asked Options) ([]Unread, error) {
	if err := CheckGitEnvironment(); err != nil {
		return nil, err
	}
	listed, err := here.Raw("ls-tree", "-r", "-z", asked.revision())
	if err != nil {
		return nil, err
	}
	var unread []Unread
	groups := map[string][]config.Game5Source{}
	type source struct{ scope, rel string }
	var sources []source
	var objects []string
	for _, record := range strings.Split(listed, "\x00") {
		kind, object, file, ok := repo.Listed(record)
		if !ok {
			continue
		}
		if strings.HasPrefix(file, config.Game5+"/") {
			continue
		}
		scope, rel, found := nestedGame5(file)
		if found {
			if asked.omitted(scope) || kind != "blob" || !config.Game5Reads(rel) {
				continue
			}
			meta, _, _ := strings.Cut(record, "\t")
			fields := strings.Fields(meta)
			if len(fields) != 3 || (fields[0] != "100644" && fields[0] != "100755") {
				continue
			}
			sources = append(sources, source{scope: scope, rel: rel})
			objects = append(objects, object)
			continue
		}
		dir := path.Dir(file)
		if path.Base(file) != gameFile || dir == top || asked.omitted(dir) {
			continue
		}
		lines, err := unreadIn(here, asked, file)
		if err != nil {
			return nil, err
		}
		unread = append(unread, lines...)
	}
	bodies, err := here.BlobBatch(objects)
	if err != nil {
		return nil, fmt.Errorf("reading nested .game5 files: %w", err)
	}
	for i, file := range sources {
		groups[file.scope] = append(groups[file.scope], config.Game5Source{
			Path: file.rel, Body: bodies[i],
		})
	}
	for _, scope := range slices.Sorted(maps.Keys(groups)) {
		parts, err := config.ParseGame5Sources(scope, groups[scope])
		if err != nil {
			return nil, fmt.Errorf("a .game5 below the top: %w", err)
		}
		for _, part := range parts {
			found := finding{file: path.Join(scope, part.Path), dir: scope}
			found.paths("omit", part.Settings.Omit(), asked.omitted)
			found.paths("exclude", part.Settings.Exclude(), asked.unswept)
			found.allowances(part.Settings.SweepAllow(), asked)
			unread = append(unread, found.unread...)
		}
	}
	return unread, nil
}

// nestedGame5 finds a .game5 source and the directory it configures.
func nestedGame5(file string) (string, string, bool) {
	parts := strings.Split(file, "/")
	for i, part := range parts {
		if part == config.Game5 && i > 0 && i < len(parts)-1 {
			return strings.Join(parts[:i], "/"), strings.Join(parts[i:], "/"), true
		}
	}
	return "", "", false
}

// unreadIn is the lines of one .game below the top that the options do
// not cover. A .game that game cannot read is the error.
func unreadIn(here repo.Repo, asked Options, file string) ([]Unread, error) {
	body, err := here.Show(asked.revision(), file)
	if err != nil {
		return nil, err
	}
	var below config.Config
	err = below.Parse(strings.NewReader(body), file, "", false)
	if err != nil {
		return nil, fmt.Errorf("a .game below the top: %v", err)
	}
	found := finding{file: file, dir: path.Dir(file)}
	found.paths("omit", below.Omit(), asked.omitted)
	found.paths("exclude", below.Exclude(), asked.unswept)
	found.allowances(below.SweepAllow(), asked)
	return found.unread, nil
}

// finding gathers the unread lines of one .game below the top.
type finding struct {
	file   string // the .game, as HEAD names it
	dir    string // its folder, which its paths are read from
	unread []Unread
}

// paths names each path a key says that the top does not cover.
func (found *finding) paths(key string, said []string,
	covered func(string) bool) {
	for _, below := range said {
		at := path.Join(found.dir, below)
		if covered(at) {
			continue
		}
		found.unread = append(found.unread, Unread{file: found.file,
			said: key + " " + below, want: key + " " + at})
	}
}

// allowances names, for each file, the kinds of sweep hit the top does
// not allow it, the files in the order of their names. A file the
// release's sweep never reads needs no allowance.
func (found *finding) allowances(below map[string][]string, asked Options) {
	for _, file := range slices.Sorted(maps.Keys(below)) {
		at := path.Join(found.dir, file)
		var missing []string
		for _, kind := range below[file] {
			if !slices.Contains(asked.allow[at], kind) {
				missing = append(missing, kind)
			}
		}
		if count.None(len(missing)) || asked.unswept(at) {
			continue
		}
		kinds := " " + strings.Join(missing, " ")
		found.unread = append(found.unread, Unread{file: found.file,
			said: "sweep allow " + file + kinds,
			want: "sweep allow " + at + kinds})
	}
}

// omitted is whether a release leaves the path out: the top omits it,
// or a folder above it, or everything. An omit is read as a path, so one
// that reaches the path only as a pattern is not seen here.
func (asked Options) omitted(at string) bool {
	for _, omit := range asked.omit {
		clean := path.Clean(omit)
		if clean == top || at == clean ||
			strings.HasPrefix(at, clean+"/") {
			return true
		}
	}
	return false
}

// unswept is whether a release's sweep never reads the path: the release
// leaves it out, or the top's sweep leaves it alone.
func (asked Options) unswept(at string) bool {
	return asked.omitted(at) || asked.excluded(at)
}

// excluded is whether the top's sweep leaves the path alone, as a file
// or as a folder: one of its prefixes begins it.
func (asked Options) excluded(at string) bool {
	for _, prefix := range asked.exclude {
		if strings.HasPrefix(at, prefix) ||
			strings.HasPrefix(at+"/", prefix) {
			return true
		}
	}
	return false
}
