package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// stacks is a stack's own repository at root/own, and a repository under
// root for each name given, with the files it holds, each with a road and
// a dist in the dotfile. the stack is named s and says the lines in game.
func stacks(t *testing.T, game []string,
	repos map[string]map[string]string) (repo.Repo, config.Config) {
	t.Helper()
	root := t.TempDir()
	own := gitTree(t, filepath.Join(root, "own"),
		map[string]string{"README.md": "the stack\n"})
	var dotfile []string
	for _, name := range slices.Sorted(maps.Keys(repos)) {
		dir := filepath.Join(root, name)
		gitTree(t, dir, repos[name])
		dotfile = slices.Concat(dotfile, block(name, dir, dir))
	}
	return own, loadedAs(t, "s", dotfile, game)
}

// settings is a repository's .game of these lines.
func settings(lines ...string) map[string]string {
	return map[string]string{".game": strings.Join(lines, "\n") + "\n"}
}

// laidFrom is the stack with its includes laid, from the roads.
func laidFrom(t *testing.T, own repo.Repo,
	cfg config.Config) (config.Config, error) {
	t.Helper()
	remotes, err := remotesFrom(cfg, "road")
	if err != nil {
		t.Fatal(err)
	}
	return included(own, cfg, remotes, "road")
}

// namesOf is each member as name and ref.
func namesOf(members []config.Member) []string {
	var out []string
	for _, member := range members {
		out = append(out, member.Name()+" "+member.Ref())
	}
	return out
}

// an include's members are laid after the stack's own, its own includes
// followed down, a member named alike twice laid once, and theirs kept;
// what the include said is read from a .game or a .game5, and the folder
// it was read in is gone.
func TestAnIncludeLaysItsMembersAfterTheStacksOwn(t *testing.T) {
	t.Parallel()
	own, cfg := stacks(t,
		[]string{"stack slayer main", "include tools main",
			"stack pzm main"},
		map[string]map[string]string{
			"tools": settings("name tools", "stack pzm main",
				"stack crush v1 theirs", "include deeper main"),
			"deeper": {".game5/stack/members.game": "okapi main\n"},
		})
	got, err := laidFrom(t, own, cfg)
	want := []string{"slayer main", "pzm main", "crush v1", "okapi main"}
	if err != nil || !slices.Equal(namesOf(got.Stack()), want) {
		t.Fatalf("stack %v, %v; want %v", namesOf(got.Stack()), err, want)
	}
	if !got.IsTheirs("crush") || len(got.Theirs()) != count.One ||
		len(got.Includes()) != count.Nothing {
		t.Errorf("theirs %v, includes %v", got.Theirs(), got.Includes())
	}
	if len(cfg.Includes()) != count.One || len(cfg.Stack()) !=
		count.Next(count.One) {
		t.Errorf("the config given was changed: %v, %v",
			cfg.Stack(), cfg.Includes())
	}
	if _, err := os.Stat(own.Path("bin", "include", "tools")); err == nil {
		t.Error("the folder the include was read in is still there")
	}
	plain := cfg.Stacked([]config.Member{config.NewMember("a", "main")}, nil)
	if same, err := included(own, plain, nil, "road"); err != nil ||
		!slices.Equal(namesOf(same.Stack()), []string{"a main"}) {
		t.Errorf("no includes: %v, %v", namesOf(same.Stack()), err)
	}
}

// an include that says its stack in a .game5, and one in both, are read
// as a tree of its own is: the .game5 stands where both say a thing, and
// both add to a list.
func TestAnIncludeIsReadFromBothLayouts(t *testing.T) {
	t.Parallel()
	own, cfg := stacks(t, []string{"include tools main"},
		map[string]map[string]string{"tools": {
			".game":                     "stack a main\n",
			".game5/stack/members.game": "b v2 theirs\n",
		}})
	got, err := laidFrom(t, own, cfg)
	if err != nil || !slices.Equal(namesOf(got.Stack()),
		[]string{"a main", "b v2"}) || !got.IsTheirs("b") {
		t.Errorf("stack %v, theirs %v, %v", namesOf(got.Stack()),
			got.Theirs(), err)
	}
}

// what a stack cannot build as one is refused, and says where.
func TestAnIncludeIsRefusedWhereItCannotBeOne(t *testing.T) {
	t.Parallel()
	tools := settings("name tools", "stack pzm main", "stack crush v1 theirs")
	for _, each := range []struct {
		game  []string
		inner map[string]string
		want  string
	}{
		{[]string{"stack pzm v2", "include tools main"}, tools,
			"pzm is v2 in s and main in s > tools; a stack builds it once"},
		{[]string{"stack crush v1", "include tools main"}, tools,
			"crush is v1 in s and v1 theirs in s > tools"},
		{[]string{"include tools main"}, settings("include deeper main"),
			"s > tools > deeper includes tools, which it came through"},
		{[]string{"include tools main"}, settings("include s main"),
			"s > tools includes s, which it came through"},
		{[]string{"include tools nope"}, tools,
			"include tools at nope from "},
		{[]string{"include tools main"}, settings("lint nonsense"),
			"include tools at main: .game:1: "},
		{[]string{"include nobody main"}, tools,
			"no road for nobody in "},
		{[]string{"include tools main"},
			map[string]string{"README.md": "no settings\n"},
			"include tools at main has no .game or .game5, so it " +
				"names no stack"},
		{[]string{"include tools main"}, settings("name tools"),
			"include tools at main says no stack, so it names no members"},
		{[]string{"include tools main"},
			settings("stack a main", "patches charm/patches"),
			"include tools carries patches"},
	} {
		own, cfg := stacks(t, each.game, map[string]map[string]string{
			"tools": each.inner, "deeper": settings("include tools main"),
			"s": settings("include tools main"),
		})
		_, err := laidFrom(t, own, cfg)
		if err == nil || !strings.Contains(err.Error(), each.want) {
			t.Errorf("%q: %v, want %q", each.game, err, each.want)
		}
	}
}

// an include with patches in its patches folder is refused, since no
// include lays them.
func TestAnIncludeWithAPatchesFolderIsRefused(t *testing.T) {
	t.Parallel()
	own, cfg := stacks(t, []string{"include tools main"},
		map[string]map[string]string{"tools": settings("stack a main")})
	dir := cfg.Remotes(false)["tools"][count.First]
	commitFiles(t, dir, map[string]string{"patches/a/1.patch": "x\n"})
	_, err := laidFrom(t, own, cfg)
	if err == nil || !strings.Contains(err.Error(),
		"include tools carries patches") {
		t.Errorf("patches: %v", err)
	}
}

// build stack, release stack and patch each follow an include, and stop
// at one they cannot follow.
func TestTheStackVerbsFollowAnInclude(t *testing.T) {
	t.Parallel()
	own, cfg := stacks(t, []string{"include tools main"},
		map[string]map[string]string{
			"tools": settings("stack a main"), "a": settings("name a"),
		})
	var out bytes.Buffer
	err := argsBuildStack(t, own, cfg, []string{"--from", "road"}, &out,
		lintChild{}.child)
	if err != nil || !strings.Contains(out.String(),
		"stack: 1 members from road") {
		t.Errorf("build stack: %v\n%s", err, out.String())
	}
	cloned := own.Path("bin", "stack", "a", ".game")
	if _, err := os.Stat(cloned); err != nil {
		t.Errorf("the included member was not cloned: %v", err)
	}
	out.Reset()
	err = verbTo(t, "patch", patchVerb, own, cfg,
		[]string{"--from", "road", "--dry"}, &out)
	if err != nil || out.String() != "patch a: no patches\n" {
		t.Errorf("patch: %v\n%s", err, out.String())
	}
	out.Reset()
	write(t, filepath.Join(own.Dir(), "a", ".game"), "name a\n")
	err = argsBuildStack(t, own, cfg, []string{"--here"}, &out,
		lintChild{}.child)
	if err != nil || !strings.Contains(out.String(),
		"stack: 1 members from this clone") {
		t.Errorf("build stack --here: %v\n%s", err, out.String())
	}
}

// release stack lays an include's members in the stack it prepares.
func TestReleaseStackFollowsAnInclude(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	own := gitTree(t, filepath.Join(root, "own"),
		map[string]string{"README.md": "the stack\n"})
	dist := filepath.Join(root, "dist.git")
	gitAt(t, root, "init", "-q", "-b", "main", "--bare", dist)
	tools := gitTree(t, filepath.Join(root, "tools"),
		settings("stack a main"))
	member := gitTree(t, filepath.Join(root, "a"), map[string]string{
		"go.mod": "module example.com/a\n\ngo 1.26\n",
		"a.go":   "package a\n\n// A is a.\nfunc A() {}\n",
		".game":  "name a\n",
	})
	projects := slices.Concat(block("s", "", dist),
		block("tools", "", tools.Dir()), block("a", "", member.Dir()))
	cfg := loadedAs(t, "s", projects, []string{"include tools main"})
	var out bytes.Buffer
	err := releaseStack(own, cfg, "v1", "dist", releaseCheckAsk{}, &out, testCommit,
		testBuilt)
	if err != nil || !strings.Contains(out.String(),
		"stack s v1: 1 members from their dists, prepared ") {
		t.Fatalf("release stack: %v\n%s", err, out.String())
	}
	if files, _ := own.Git("ls-tree", "-r", "--name-only", refOf("v1")); !strings.Contains(
		files, "a/a.go") {
		t.Errorf("the included member is not in the stack:\n%s", files)
	}
}

// an include with no remote in the config is refused by each verb, and
// the stack's own members are not looked for first.
func TestTheStackVerbsRefuseAnIncludeWithNoRemote(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	own := gitTree(t, filepath.Join(root, "own"),
		map[string]string{"README.md": "the stack\n"})
	dist := filepath.Join(root, "dist.git")
	gitAt(t, root, "init", "-q", "-b", "main", "--bare", dist)
	cfg := loadedAs(t, "s", block("s", "", dist),
		[]string{"include tools main"})
	var out bytes.Buffer
	for name, verb := range map[string]func() error{
		"build stack": func() error {
			return argsBuildStack(t, own, cfg, []string{"--from", "road"},
				&out, lintChild{}.child)
		},
		"release stack": func() error {
			return releaseStack(own, cfg, "v1", "dist", releaseCheckAsk{}, &out,
				testCommit, testBuilt)
		},
		"patch": func() error {
			return verbTo(t, "patch", patchVerb, own, cfg, nil, &out)
		},
	} {
		want := "no dist for tools"
		if name == "build stack" {
			want = "no road for tools"
		}
		if err := verb(); err == nil || !strings.Contains(err.Error(),
			want) {
			t.Errorf("%s with an include with no remote: %v", name, err)
		}
	}
}

// layOf is lay called on an ls-tree line for a real blob, in a folder
// under a fresh root, and what it says.
func layOf(t *testing.T, where string) (string, int, error) {
	t.Helper()
	root := t.TempDir()
	own := gitTree(t, filepath.Join(root, "own"),
		map[string]string{"README.md": "x\n"})
	blob := gitAt(t, filepath.Join(root, "own"), "hash-object", "-w",
		"README.md")
	flat := flattened{here: own}
	dir := filepath.Join(root, "bin", "include", "tools")
	laid, err := flat.lay(dir, "100644 blob "+blob+"\t"+where)
	return root, laid, err
}

// the test: an entry whose path is local to the folder is written under
// it.
func TestAnIncludeEntryWithALocalPathIsWrittenUnderItsFolder(t *testing.T) {
	t.Parallel()
	root, laid, err := layOf(t, ".game5/stack/members.game")
	got, readErr := os.ReadFile(filepath.Join(root, "bin", "include",
		"tools", ".game5", "stack", "members.game"))
	if err != nil || laid != count.One || readErr != nil ||
		string(got) != "x\n" {
		t.Fatalf("laid %d, %v, %v, %q", laid, err, readErr, got)
	}
}

// the anti-test: an entry that climbs out of the folder, is absolute, or
// lands beside the settings where a dotfile would be read, is refused
// with its path named, and nothing is written outside the folder.
func TestAnIncludeEntryThatLeavesItsFolderIsRefused(t *testing.T) {
	t.Parallel()
	for _, where := range []string{".game5/../../x", "../x", "/abs/x",
		".game5/../.config/game/config"} {
		root, laid, err := layOf(t, where)
		if err == nil || laid != count.Nothing ||
			!strings.Contains(err.Error(), where) {
			t.Errorf("%s: laid %d, %v", where, laid, err)
		}
		for _, stray := range []string{
			filepath.Join(root, "bin", "x"),
			filepath.Join(root, "x"),
			filepath.Join(root, "bin", "include", "x"),
		} {
			if _, err := os.Stat(stray); err == nil {
				t.Errorf("%s: wrote %s", where, stray)
			}
		}
	}
}
