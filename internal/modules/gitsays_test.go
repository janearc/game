package modules_test

// each ignore case is asked of git itself with check-ignore, so the
// search and git are compared, not only told what to say.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// checkIgnoreSaysNot is git check-ignore's exit status for a path it
// does not ignore.
const checkIgnoreSaysNot = 1

// gitIgnores is whether git ignores the path rel under root.
func gitIgnores(t *testing.T, root, rel string) bool {
	t.Helper()
	cmd := exec.Command("git", "check-ignore", "-q", rel)
	cmd.Dir = root
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == checkIgnoreSaysNot {
		return false
	}
	if err != nil {
		t.Fatalf("git check-ignore %s: %v", rel, err)
	}
	return true
}

// ignoreCase is one tree: its .gitignore, its info/exclude, a module
// at dir, the files besides, and whether the module is found.
type ignoreCase struct {
	name    string
	ignore  string
	exclude string
	dir     string
	files   map[string]string
	kept    bool
}

// ignoreCases are the rules git has that a search must agree with.
var ignoreCases = []ignoreCase{
	{name: "a .gitignore outranks info/exclude", ignore: "build/\n",
		exclude: "!build/\n", dir: "build"},
	{name: "a later negation wins", ignore: "gogpu/\n!gogpu/\n",
		dir: "native/gogpu", kept: true},
	{name: "an earlier negation loses", ignore: "!gogpu/\ngogpu/\n",
		dir: "native/gogpu"},
	{name: "an anchored pattern is the top's", ignore: "/gogpu\n",
		dir: "native/gogpu", kept: true},
	{name: "an anchored pattern at the top", ignore: "/native\n",
		dir: "native"},
	{name: "a directory pattern passes a file by", ignore: "gogpu/\n",
		dir: "native", files: map[string]string{"native/gogpu": "x\n"},
		kept: true},
	{name: "a directory pattern takes a directory", ignore: "gogpu/\n",
		dir: "native/gogpu"},
	{name: "a leading **/ is any depth", ignore: "**/third_party/\n",
		dir: "native/third_party"},
	{name: "a trailing /** is not the directory itself",
		ignore: "third_party/**\n!third_party/gogpu/\n",
		dir:    "third_party/gogpu", kept: true},
	{name: "a trailing /** takes what is inside",
		ignore: "third_party/**\n", dir: "third_party/gogpu"},
	{name: "a deeper .gitignore outranks a shallower", ignore: "gogpu/\n",
		dir:   "native/gogpu",
		files: map[string]string{"native/.gitignore": "!gogpu/\n"},
		kept:  true},
}

// laidCase is the case's tree as a git tree with nothing added.
func laidCase(t *testing.T, each ignoreCase) string {
	t.Helper()
	files := map[string]string{"go.mod": modFor("example.com/root"),
		".gitignore": each.ignore, each.dir + "/go.mod": modFor("x.com/m")}
	for name, body := range each.files {
		files[name] = body
	}
	root := lay(t, files)
	gitInit(t, root)
	if each.exclude != "" {
		info := filepath.Join(root, ".git", "info")
		if err := os.MkdirAll(info, opened); err != nil {
			t.Fatal(err)
		}
		err := os.WriteFile(filepath.Join(info, "exclude"),
			[]byte(each.exclude), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// the search finds a module where git does not ignore its directory,
// and passes over one where it does, case by case.
func TestFindAgreesWithGitCheckIgnore(t *testing.T) {
	t.Parallel()
	for _, each := range ignoreCases {
		root := laidCase(t, each)
		found := slices.Contains(relsFound(t, root), each.dir)
		git := !gitIgnores(t, root, each.dir)
		if found != git || found != each.kept {
			t.Errorf("%s: found %t, git keeps %t, want %t", each.name,
				found, git, each.kept)
		}
	}
}

// linkedWorktree is a repository with the root's go.mod committed, a
// linked worktree of it, and the worktree's path. its .git is a file.
func linkedWorktree(t *testing.T) (string, string) {
	t.Helper()
	main := lay(t, map[string]string{"go.mod": modFor("example.com/root"),
		"azazel/go.mod": modFor("example.com/root/azazel")})
	gitInit(t, main)
	gitIn(t, main, "add", "go.mod", "azazel/go.mod")
	gitIn(t, main, "commit", "-q", "-m", "fixture")
	tree := filepath.Join(t.TempDir(), "tree")
	gitIn(t, main, "worktree", "add", "-q", tree)
	return main, tree
}

// a linked worktree hears the info/exclude of the repository it is of,
// which lives in the common git directory, as git does.
func TestFindInAWorktreeHearsTheCommonExclude(t *testing.T) {
	t.Parallel()
	main, tree := linkedWorktree(t)
	exclude := filepath.Join(main, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(exclude), opened); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exclude, []byte("gogpu/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := "native/third_party/gogpu"
	mod := filepath.Join(tree, filepath.FromSlash(dir), "go.mod")
	if err := os.MkdirAll(filepath.Dir(mod), opened); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mod, []byte(modFor("x.com/g")), 0o600); err != nil {
		t.Fatal(err)
	}
	found := slices.Contains(relsFound(t, tree), dir)
	if found || !gitIgnores(t, tree, dir) {
		t.Errorf("worktree: found %t, git ignores %t", found,
			gitIgnores(t, tree, dir))
	}
}

// userIgnore writes the user's default ignore file, with no
// core.excludesfile set, under a home of the test's own, with
// XDG_CONFIG_HOME at xdg or unset when it is empty.
func userIgnore(t *testing.T, xdg bool) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := filepath.Join(home, ".config")
	t.Setenv("XDG_CONFIG_HOME", "")
	if xdg {
		config = t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", config)
	}
	file := filepath.Join(config, "git", "ignore")
	if err := os.MkdirAll(filepath.Dir(file), opened); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("gogpu/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// ownExcludes is a git config that sets core.excludesFile in the ~/
// form, with the key in git's own mixed case.
const ownExcludes = "[core]\n\texcludesFile = ~/own-ignore\n"

// configuredHome is a home of the test's own whose git config, in
// ~/.gitconfig or, with xdg, in $XDG_CONFIG_HOME/git/config, sets
// core.excludesFile in the ~/ form to a file of gogpu/. the default
// file, which must then go unread, names azazel/.
func configuredHome(t *testing.T, xdg bool) {
	t.Helper()
	home, config := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", config)
	settings := filepath.Join(home, ".gitconfig")
	if xdg {
		settings = filepath.Join(config, "git", "config")
	}
	for file, body := range map[string]string{
		settings:                               ownExcludes,
		filepath.Join(home, "own-ignore"):      "gogpu/\n",
		filepath.Join(config, "git", "ignore"): "azazel/\n",
	} {
		if err := os.MkdirAll(filepath.Dir(file), opened); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// core.excludesFile, set in either config and in the ~/ form, is read,
// and the default file is not, as git does.
func TestFindHearsTheConfiguredExcludesFile(t *testing.T) {
	for _, xdg := range []bool{false, true} {
		configuredHome(t, xdg)
		root := ignoring(t, "")
		gitInit(t, root)
		found := relsFound(t, root)
		gogpu := "native/third_party/gogpu"
		if slices.Contains(found, gogpu) || !gitIgnores(t, root, gogpu) ||
			!slices.Contains(found, "azazel") ||
			gitIgnores(t, root, "azazel") {
			t.Errorf("xdg %t: found %v", xdg, found)
		}
	}
}

// info/exclude outranks core.excludesFile, as git ranks them.
func TestFindRanksInfoExcludeOverTheExcludesFile(t *testing.T) {
	configuredHome(t, false)
	root := ignoring(t, "")
	gitInit(t, root)
	exclude := filepath.Join(root, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(exclude), opened); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exclude, []byte("!gogpu/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gogpu := "native/third_party/gogpu"
	found := slices.Contains(relsFound(t, root), gogpu)
	if !found || gitIgnores(t, root, gogpu) {
		t.Errorf("found %t, git ignores %t", found,
			gitIgnores(t, root, gogpu))
	}
}

// core.excludesFile set in the repository's own config is read, as git
// reads it, after the user's.
func TestFindHearsTheRepositorysExcludesFile(t *testing.T) {
	t.Parallel()
	root := ignoring(t, "")
	gitInit(t, root)
	own := filepath.Join(t.TempDir(), "local-ignore")
	if err := os.WriteFile(own, []byte("gogpu/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "config", "core.excludesFile", own)
	gogpu := "native/third_party/gogpu"
	found := slices.Contains(relsFound(t, root), gogpu)
	if found || !gitIgnores(t, root, gogpu) {
		t.Errorf("found %t, git ignores %t", found,
			gitIgnores(t, root, gogpu))
	}
}

// with core.excludesfile unset, git reads $XDG_CONFIG_HOME/git/ignore,
// else ~/.config/git/ignore, and so does the search.
func TestFindHearsTheUsersDefaultIgnore(t *testing.T) {
	for _, xdg := range []bool{true, false} {
		userIgnore(t, xdg)
		root := ignoring(t, "")
		gitInit(t, root)
		dir := "native/third_party/gogpu"
		found := slices.Contains(relsFound(t, root), dir)
		if found || !gitIgnores(t, root, dir) {
			t.Errorf("xdg %t: found %t, git ignores %t", xdg, found,
				gitIgnores(t, root, dir))
		}
	}
}
