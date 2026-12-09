package modules

// where git keeps what a search's ignore rules are read from: the top
// of the tree, the git directory its shared files are in, the files
// the index tracks, and the user's own excludes.

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
)

// the names git gives its own files and settings.
const (
	// gitFolder is the directory, or the file, that makes its parent the
	// top of a git tree.
	gitFolder = ".git"
	// gitdirLine starts a .git file, naming the git directory it is.
	gitdirLine = "gitdir:"
	// commonDirFile names, in a linked worktree's git directory, the git
	// directory it shares with the repository.
	commonDirFile = "commondir"
	// coreSection and excludesOption are core.excludesfile.
	coreSection    = "core"
	excludesOption = "excludesfile"
	// homeMark starts a path from the user's home.
	homeMark = "~/"
	// xdgVariable names the user's config directory, ~/.config when
	// unset or empty.
	xdgVariable = "XDG_CONFIG_HOME"
)

// systemConfig is the system's git config, as go-git reads it.
const systemConfig = "/etc/gitconfig"

// repositoryConfig is a repository's own git config, in its common git
// directory.
const repositoryConfig = "config"

// excludeFile is the repository's own rules that are not committed,
// from its common git directory.
var excludeFile = []string{"info", "exclude"}

// gitTop is the top of the git tree dir is in: the nearest directory at
// or above it that holds .git. false when there is none.
func gitTop(dir string) (string, bool) {
	for {
		if _, err := os.Lstat(filepath.Join(dir, gitFolder)); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// commonDir is the git directory a tree's shared files are in, its
// info/exclude among them: .git itself; for a .git file, the git
// directory it names; and for a linked worktree, that one's commondir.
func commonDir(top string) string {
	dot := filepath.Join(top, gitFolder)
	body, err := os.ReadFile(dot)
	if err != nil {
		return dot
	}
	named, found := strings.CutPrefix(strings.TrimSpace(string(body)),
		gitdirLine)
	if !found {
		return dot
	}
	gitDir := resolved(top, strings.TrimSpace(named))
	shared, err := os.ReadFile(filepath.Join(gitDir, commonDirFile))
	if err != nil {
		return gitDir
	}
	return resolved(gitDir, strings.TrimSpace(string(shared)))
}

// resolved is a path git wrote, whole, or relative to base.
func resolved(base, named string) string {
	if filepath.IsAbs(named) {
		return named
	}
	return filepath.Join(base, named)
}

// trackedDirs is every directory, slash separated from the top of the
// tree, holding a file the index tracks at any depth: git never ignores
// a tracked path. the index is read once; a directory met again stops
// the climb, as its parents are already in.
func trackedDirs(top string) (map[string]bool, error) {
	opened, err := git.PlainOpenWithOptions(top,
		&git.PlainOpenOptions{EnableDotGitCommonDir: true})
	if err != nil {
		return nil, err
	}
	index, err := opened.Storer.Index()
	if err != nil {
		return nil, err
	}
	dirs := map[string]bool{}
	for _, entry := range index.Entries {
		dir := path.Dir(entry.Name)
		for ; dir != Root && !dirs[dir]; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	return dirs, nil
}

// userExcludes is core.excludesfile as git reads it for the tree at top:
// from the system's config, the user's, then the repository's own in
// its common git directory, the last that sets it winning; with none
// set, git's default, the user's config directory's git/ignore.
func userExcludes(top string) string {
	home, _ := os.UserHomeDir()
	configured := ""
	for _, file := range []string{systemConfig,
		filepath.Join(userConfigDir(home), "git", "config"),
		filepath.Join(home, ".gitconfig"),
		filepath.Join(commonDir(top), repositoryConfig)} {
		if set := excludesIn(file); set != "" {
			configured = set
		}
	}
	if configured == "" {
		return filepath.Join(userConfigDir(home), "git", "ignore")
	}
	if rest, found := strings.CutPrefix(configured, homeMark); found {
		return filepath.Join(home, rest)
	}
	return configured
}

// userConfigDir is $XDG_CONFIG_HOME, or ~/.config when it is unset or
// empty, as git reads it.
func userConfigDir(home string) string {
	if xdg := os.Getenv(xdgVariable); xdg != "" {
		return xdg
	}
	return filepath.Join(home, ".config")
}

// excludesIn is the core.excludesfile a git config file sets, empty
// when it sets none or cannot be read.
func excludesIn(file string) string {
	opened, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer opened.Close()
	read, err := config.ReadConfig(opened)
	if err != nil {
		return ""
	}
	return read.Raw.Section(coreSection).Option(excludesOption)
}
