package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// withIncluded is the stack's config with each include's members laid in
// it, and the remote of every member of that: what the stack verbs read
// before they place a member. a stack with no includes is as it was.
func withIncluded(
	here repo.Repo,
	cfg config.Config,
	from string,
) (config.Config, map[string]string, error) {
	remotes, err := remotesFrom(cfg, from)
	if err != nil || count.None(len(cfg.Includes())) {
		return cfg, remotes, err
	}
	cfg, err = included(here, cfg, remotes, from)
	if err != nil {
		return cfg, nil, err
	}
	// the members the includes brought have remotes of their own to be
	// found, and to be refused when there are several
	remotes, err = remotesFrom(cfg, from)
	return cfg, remotes, err
}

// included is the stack with each include laid: the members of the stack
// it names, read at its ref from its remote, and of the stacks that one
// includes, followed down. the stack's own members come first, then each
// include's in the order the includes are said, depth first.
//
// members are flat under their names, so one that two stacks name is
// built once when they name it alike, and refused when they do not. an
// include that leads back to a stack it came through is refused, and so
// is one carrying patches, which no include lays.
func included(
	here repo.Repo,
	cfg config.Config,
	remotes map[string]string,
	from string,
) (config.Config, error) {
	if count.None(len(cfg.Includes())) {
		return cfg, nil
	}
	flat := flattened{
		here:  here,
		url:   memberURL(here, cfg, remotes, from),
		named: map[string]saidAt{},
	}
	if err := flat.take(cfg, []string{cfg.Named()}); err != nil {
		return cfg, err
	}
	return cfg.Stacked(flat.stack, flat.theirs), nil
}

// flattened is the members found so far, in order, with where each was
// first named.
type flattened struct {
	here   repo.Repo
	url    func(string) (string, error)
	stack  []config.Member
	theirs []string
	named  map[string]saidAt
}

// saidAt is a member as a stack names it, ref and theirs, and the stack
// that does, by the includes that lead to it.
type saidAt struct {
	said, where string
}

// take lays one stack's members and then its includes, reached by path,
// each include's followed down.
func (flat *flattened) take(cfg config.Config, path []string) error {
	where := strings.Join(path, " > ")
	for _, member := range cfg.Stack() {
		name, theirs := member.Name(), cfg.IsTheirs(member.Name())
		err := flat.member(name, member.Ref(), theirs, where)
		if err != nil {
			return err
		}
	}
	for _, include := range cfg.Includes() {
		name := include.Name()
		if slices.Contains(path, name) {
			return fmt.Errorf(
				"%s includes %s, which it came through",
				where,
				name,
			)
		}
		inner, err := flat.fetch(name, include.Ref())
		if err != nil {
			return err
		}
		next := slices.Concat(path, []string{name})
		if err := flat.take(inner, next); err != nil {
			return err
		}
	}
	return nil
}

// member lays one member, or passes over one laid already alike.
func (flat *flattened) member(name, ref string, theirs bool,
	where string) error {
	said := ref
	if theirs {
		said += " theirs"
	}
	if held, ok := flat.named[name]; ok {
		if held.said == said {
			return nil
		}
		return fmt.Errorf(
			"%s is %s in %s and %s in %s; a stack builds it once",
			name, held.said, held.where, said, where,
		)
	}
	flat.named[name] = saidAt{said: said, where: where}
	flat.stack = append(flat.stack, config.NewMember(name, ref))
	if theirs {
		flat.theirs = append(flat.theirs, name)
	}
	return nil
}

// fetch is an included stack's own settings, read at its ref from its
// remote, fetched under refs/game/include.
func (flat *flattened) fetch(name, ref string) (config.Config, error) {
	var inner config.Config
	url, err := flat.url(name)
	if err != nil {
		return inner, err
	}
	at := "refs/game/include/" + name
	if _, err := flat.here.Git(
		"fetch", "-q", "--no-tags", url, "+"+ref+":"+at,
	); err != nil {
		return inner, fmt.Errorf("include %s at %s from %s: %v",
			name, ref, url, err)
	}
	patches, err := flat.here.Git("ls-tree", "--name-only", at, "patches")
	if err != nil {
		return inner, fmt.Errorf("include %s: %v", name, err)
	}
	if patches != "" {
		return inner, flat.carries(name)
	}
	inner, err = flat.settings(name, ref, at)
	if err != nil {
		return inner, err
	}
	if count.Positive(len(inner.Patches())) {
		return inner, flat.carries(name)
	}
	if count.None(len(inner.Stack()) + len(inner.Includes())) {
		return inner, fmt.Errorf("include %s at %s says no stack, so "+
			"it names no members", name, ref)
	}
	return inner, nil
}

// carries is the refusal of an include that has patches.
func (flat *flattened) carries(name string) error {
	return fmt.Errorf("include %s carries patches, which no include "+
		"lays; move them to this stack", name)
}

// settings is what an included stack's .game and .game5 say, read as a
// tree of its own is read: the files of both laid under bin/include in
// this repository, and loaded from there with nothing of the caller's
// config. the folder is removed after.
func (flat *flattened) settings(
	name, ref, at string,
) (config.Config, error) {
	var none config.Config
	listed, err := flat.here.Git("ls-tree", "-r", "-z", at, "--",
		".game", config.Game5)
	if err != nil {
		return none, fmt.Errorf("include %s: %v", name, err)
	}
	dir := flat.here.Path("bin", "include", name)
	if err := makeBin(flat.here.Dir()); err != nil {
		return none, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return none, err
	}
	defer os.RemoveAll(dir)
	laid := count.Nothing
	for _, entry := range strings.Split(listed, "\x00") {
		made, err := flat.lay(dir, entry)
		if err != nil {
			return none, fmt.Errorf("include %s: %v", name, err)
		}
		laid += made
	}
	if count.None(laid) {
		return none, fmt.Errorf("include %s at %s has no .game or "+
			".game5, so it names no stack", name, ref)
	}
	cfg, err := config.Load(dir, dir, dir)
	if err != nil {
		said := strings.ReplaceAll(err.Error(),
			dir+string(filepath.Separator), "")
		return none, fmt.Errorf("include %s at %s: %s", name, ref, said)
	}
	return cfg, nil
}

// lay writes one entry of ls-tree under dir, if it is a plain file, and
// says how many it wrote. a link or anything else is left, as the
// reading of a .game5 leaves what is not a plain file.
func (flat *flattened) lay(dir, entry string) (int, error) {
	info, where, found := strings.Cut(entry, "\t")
	words := strings.Fields(info)
	if !found || len(words) != tripleWords ||
		words[modeWord] != "100644" && words[modeWord] != "100755" {
		return count.Nothing, nil
	}
	body, err := flat.here.Blob(words[objectWord])
	if err != nil {
		return count.Nothing, err
	}
	if !local(where) {
		return count.Nothing, fmt.Errorf("the path %q leaves the "+
			"folder it is laid in", where)
	}
	to := filepath.Join(dir, filepath.FromSlash(path.Clean(where)))
	if err := os.MkdirAll(filepath.Dir(to), folderMode); err != nil {
		return count.Nothing, err
	}
	return count.One, os.WriteFile(to, []byte(body), ownerWrites)
}

// local is whether a slash path from a tree is one of an include's
// settings, .game or a file under .game5, and so stays in the folder it
// is laid in.
//
// a damaged or confused tree could name one that climbs out, is
// absolute, or lands beside the settings where a dotfile is read; the
// include is then refused and nothing is written.
func local(where string) bool {
	clean := path.Clean(where)
	settings := clean == ".game" || strings.HasPrefix(clean, ".game5/")
	return settings && filepath.IsLocal(filepath.FromSlash(clean))
}

// the words ls-tree says before the tab, as it defines them: mode, type
// and object.
const (
	tripleWords = 3 // defined by git ls-tree: mode, type, object
	modeWord    = 0 // defined by git ls-tree: the first
	objectWord  = 2 // defined by git ls-tree: the third
)
