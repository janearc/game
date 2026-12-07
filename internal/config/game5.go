package config

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/janearc/game/internal/count"
)

// Game5 is the directory of small files a repository may say its settings
// in, beside or instead of .game. doc/game5-directory.md says how it is
// read.
const Game5 = ".game5"

// game5File is the ending of every file read in Game5.
const game5File = ".game"

// Warning is one thing read past in a repository's settings: the file,
// the line when there is one, and what was found and what was done.
type Warning struct {
	path string
	at   int
	says string
}

// Path is the file the warning is about.
func (warning Warning) Path() string { return warning.path }

// Line is the line the warning is about, from one; zero is the whole file.
func (warning Warning) Line() int { return warning.at }

// Says is what was found and what was done.
func (warning Warning) Says() string { return warning.says }

// String is the warning as file:line: says, or file: says for a whole
// file.
func (warning Warning) String() string {
	if count.None(warning.at) {
		return warning.path + ": " + warning.says
	}
	return fmt.Sprintf("%s:%d: %s", warning.path, warning.at, warning.says)
}

// Warnings is what reading the repository's settings warned about, in the
// order it was found.
func (cfg Config) Warnings() []Warning { return slices.Clone(cfg.warnings) }

// warn keeps a warning about a file, or a line of one.
func (cfg *Config) warn(where string, at int, format string, args ...any) {
	cfg.warnings = append(cfg.warnings, Warning{
		path: where, at: at, says: fmt.Sprintf(format, args...),
	})
}

// plurals is, for every list key a repository may say, the folder a tool
// that writes a Game5 puts its lines in. the key's own name is a folder
// for it too.
var plurals = map[string]string{
	"lint": "lint", "omit": "omissions", "target": "targets",
	"run": "runs", "exclude": "excludes", "var": "vars",
	"hook": "hooks", "needs": "needs", "wants": "wants",
	"patches": "patches", "stack": "stack", "include": "includes",
	"cover": "cover",
	"gpu":   "gpu", "sweep": "sweep",
}

// KeyFor is the key a folder at the top of a Game5 gives its files'
// lines, and whether the folder names one.
func KeyFor(folder string) (string, bool) {
	if _, key := plurals[folder]; key {
		return folder, true
	}
	for key, plural := range plurals {
		if plural == folder {
			return key, true
		}
	}
	return "", false
}

// FolderFor is the folder a key's lines are written in, and whether the
// key has one. a key said once has none: it goes in a top-level file.
func FolderFor(key string) (string, bool) {
	folder, held := plurals[key]
	return folder, held
}

// skipped is the folders at the top of a Game5 that hold no settings:
// test results and analysis. they are not read and not warned about.
var skipped = []string{"testing", "metrics"}

// once is the keys a repository says once. said in two files, the later
// stands and both are named.
var once = []string{
	"author", "license", "words", "name", "rapid", "gomaxprocs",
	"timeout",
}

// directory is one Game5 being read into a config: where it is, the var
// lines of vars/ read so far, the file that said each key said once, and
// the errors of lines that could not stand.
type directory struct {
	cfg    *Config
	repo   string
	home   string
	vars   []string
	said   map[string]string
	failed []error
}

// gathering is the files of a Game5 found so far, by their slash path
// under the repository, and the config that is warned.
type gathering struct {
	cfg   *Config
	repo  string
	files []string
}

// foldGame5 reads the repository's Game5, if it has one, after .game. it
// reads only under repo, through a root that cannot be left, and follows
// no link.
func (cfg *Config) foldGame5(repo, home string) error {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return absent(err)
	}
	defer root.Close()
	files, err := cfg.gather(root, repo)
	if err != nil || count.None(len(files)) {
		return err
	}
	read := directory{
		cfg: cfg, repo: repo, home: home, said: map[string]string{},
	}
	for _, rel := range files {
		raw, err := root.ReadFile(rel)
		if err != nil {
			return err
		}
		read.file(rel, string(raw))
	}
	return errors.Join(read.failed...)
}

// absent is nil for a file or directory that is not there, which is
// read as nothing said, and the error otherwise.
func absent(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// saysSettings is whether the Game5 holds anything but what game keeps
// there itself: testing and metrics are results, not settings, and a
// repository that has only those is still its .game's.
//
// a Game5 that is not a directory, or that cannot be read, says
// something, whatever it is: what cannot be looked at is never written
// over.
func saysSettings(root *os.Root) bool {
	info, err := root.Lstat(Game5)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return true
	}
	entries, err := fs.ReadDir(root.FS(), Game5)
	if err != nil {
		return true
	}
	return slices.ContainsFunc(entries, func(entry fs.DirEntry) bool {
		return !slices.Contains(skipped, entry.Name())
	})
}

// gather is the files of the Game5 to read, in the order they are read,
// with every warning about the directory itself said.
func (cfg *Config) gather(root *os.Root, repo string) ([]string, error) {
	info, err := root.Lstat(Game5)
	if err != nil {
		return nil, absent(err)
	}
	where := filepath.Join(repo, Game5)
	if !info.IsDir() {
		cfg.warn(where, count.Nothing, "not a directory; not read")
		return nil, nil
	}
	if _, err := root.Lstat(".game"); err == nil && saysSettings(root) {
		cfg.warn(filepath.Join(repo, ".game"), count.Nothing,
			"this repository has .game and .game5; .game is "+
				"read first and .game5 stands where both say "+
				"a thing")
	}
	found := gathering{cfg: cfg, repo: repo}
	err = fs.WalkDir(root.FS(), Game5, found.visit)
	return ordered(found.files), err
}

// visit takes one entry of the walk: a folder is entered or skipped, and
// a file is kept or warned about.
func (found *gathering) visit(rel string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	where := filepath.Join(found.repo, filepath.FromSlash(rel))
	switch {
	case rel == Game5:
	case entry.IsDir():
		return found.folder(rel, where)
	case !entry.Type().IsRegular():
		found.cfg.warn(where, count.Nothing,
			"not a plain file; not read")
	case !strings.HasSuffix(rel, game5File):
		found.cfg.warn(where, count.Nothing,
			"not a .game file; not read")
	default:
		found.files = append(found.files, rel)
	}
	return nil
}

// folder is whether a folder is entered. at the top, testing and metrics
// are skipped and a folder that names no key is warned about and skipped;
// below the top, every folder is a word and is entered.
func (found *gathering) folder(rel, where string) error {
	parent, name := path.Split(rel)
	if parent != Game5+"/" {
		return nil
	}
	if slices.Contains(skipped, name) {
		return fs.SkipDir
	}
	if _, known := KeyFor(name); !known {
		found.cfg.warn(where, count.Nothing,
			"no key is named %s; the folder is not read", name)
		return fs.SkipDir
	}
	return nil
}

// ordered is the files in byte order of their paths, with vars/ first.
func ordered(files []string) []string {
	slices.SortFunc(files, func(one, other string) int {
		return cmp.Or(
			cmp.Compare(rank(one), rank(other)),
			strings.Compare(one, other),
		)
	})
	return files
}

// rank puts the files under vars/ before every other.
func rank(rel string) int {
	if words := leading(rel); count.Positive(len(words)) &&
		words[first] == "var" {
		return count.Nothing
	}
	return count.One
}

// leading is the words a file's folders put before each of its lines:
// the key the top folder names, then each folder below it as written. a
// file at the top of the Game5 has none.
func leading(rel string) []string {
	folders := strings.Split(path.Dir(rel), "/")[second:]
	if count.None(len(folders)) {
		return nil
	}
	key, _ := KeyFor(folders[first])
	return append([]string{key}, folders[second:]...)
}

// file reads one file of the Game5 into the config: its lines made whole,
// the vars of vars/ added, then read as .game is.
func (read *directory) file(rel, raw string) {
	where := filepath.Join(read.repo, filepath.FromSlash(rel))
	if strings.TrimSpace(raw) == "" {
		read.cfg.warn(where, count.Nothing,
			"the file is empty; nothing read")
		return
	}
	words := leading(rel)
	lines := strings.Split(raw, "\n")
	for i, text := range lines {
		lines[i] = read.line(where, count.Next(i), words, text)
	}
	own := varLines(lines)
	lines = append(lines, others(read.vars, own)...)
	text := strings.Join(lines, "\n") + "\n"
	err := read.cfg.Parse(strings.NewReader(text), where, read.home, false)
	if err != nil {
		read.failed = append(read.failed, err)
		return
	}
	if rank(rel) == count.Nothing {
		read.vars = append(read.vars, own...)
	}
}

// line is one line of a file made whole: blank and comment lines are
// kept as nothing, a top-level line is its own, and any other has its
// folders' words put before it.
func (read *directory) line(where string, at int, words []string,
	text string) string {
	said := strings.TrimSpace(text)
	if said == "" || strings.HasPrefix(said, "#") {
		return ""
	}
	if count.None(len(words)) {
		return read.whole(where, at, text)
	}
	lead := strings.Join(words, " ")
	if rest, again := cutWords(said, words); again {
		read.cfg.warn(where, at, "the line says %q again, which its "+
			"path says; read as %q", lead, rest)
		said = rest
	}
	return lead + " " + said
}

// whole is a top-level line, which says its own key. a game line is not
// read, and a key said once is noted with the file that said it.
func (read *directory) whole(where string, at int, text string) string {
	key, _ := firstWord(strings.TrimSpace(text))
	if key == "game" {
		read.cfg.warn(where, at, "game is not said in .game5, whose "+
			"being here says the repository is game5's; the line "+
			"is not read")
		return ""
	}
	if !slices.Contains(once, key) {
		return text
	}
	if before, held := read.said[key]; held && before != where {
		read.cfg.warn(where, at, "%s is said in %s too; the "+
			"later, %s, stands", key, before, where)
	}
	read.said[key] = where
	return text
}

// firstWord is a line's first word and what follows it, its spaces and
// tabs taken off the front.
func firstWord(said string) (word, rest string) {
	end := strings.IndexAny(said, " \t")
	if end < count.Nothing {
		return said, ""
	}
	return said[:end], strings.TrimLeft(said[end:], " \t")
}

// cutWords is a line with the words taken off its front, and whether it
// began with all of them, in order.
func cutWords(said string, words []string) (string, bool) {
	rest := said
	for _, word := range words {
		head, tail := firstWord(rest)
		if head != word {
			return said, false
		}
		rest = tail
	}
	return rest, true
}

// varLines is the var lines among a file's lines, made whole.
func varLines(lines []string) []string {
	var out []string
	for _, text := range lines {
		if key, _ := firstWord(strings.TrimSpace(text)); key == "var" {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out
}

// others is the var lines of vars/ that a file does not define itself: a
// file's own var stands in that file.
func others(vars, own []string) []string {
	mine := map[string]bool{}
	for _, text := range own {
		mine[varName(text)] = true
	}
	var out []string
	for _, text := range vars {
		if !mine[varName(text)] {
			out = append(out, text)
		}
	}
	return out
}

// varName is the name a whole var line defines.
func varName(text string) string {
	_, rest := firstWord(text)
	name, _ := firstWord(rest)
	return name
}
