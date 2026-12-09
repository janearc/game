package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/count"
)

// ErrConverted is the refusal when the repository already has a Game5.
var ErrConverted = errors.New(Game5 + " is already here")

// noHome is the home a conversion reads under. nothing is read from it.
const noHome = "/nonexistent-home"

// projectFile is the file whole lines go in, said once or with no folder.
const projectFile = "project" + game5File

// Made is one file a conversion writes: its slash path under the
// repository, its text, and how many settings it holds.
type Made struct {
	Path     string
	Text     string
	Settings int
}

// Conversion is the Game5 a .game becomes: its files in byte order of
// their paths, and the game line, if the .game had one, that is dropped.
type Conversion struct {
	Files   []Made
	Dropped string
	source  string
}

// setting is one setting of a .game: the comments directly above it, its
// key, the words after the key, and the line as it was said.
type setting struct {
	comments []string
	key      string
	rest     string
	line     string
}

// sections is a .game cut into what each part goes with: the comments
// before the first setting, every setting, the comments after the last,
// and the game line, if there was one.
type sections struct {
	header  []string
	entries []setting
	footer  []string
	dropped string
	game    bool
}

// trimmed is lines without the blank ones at the end.
func trimmed(lines []string) []string {
	for count.Positive(len(lines)) &&
		lines[count.Last(len(lines))] == "" {
		lines = lines[:count.Last(len(lines))]
	}
	return lines
}

// afterKey is the words after a key, with the equals sign that may stand
// between a key and its value taken off.
func afterKey(rest string) string {
	word, tail := firstWord(rest)
	if word == "=" {
		return tail
	}
	return rest
}

// cut is a .game's text cut into its sections.
func cut(raw string) sections {
	var got sections
	var pending []string
	seen := false
	for _, text := range strings.Split(raw, "\n") {
		said := strings.TrimSpace(text)
		switch {
		case said == "":
			if count.Positive(len(pending)) {
				pending = append(pending, "")
			}
		case strings.HasPrefix(said, "#"):
			pending = append(pending, said)
		default:
			key, rest := firstWord(said)
			rest = afterKey(rest)
			if key == "game" {
				got.dropped, got.game = rest, true
				continue
			}
			made := setting{key: key, rest: rest, line: said}
			if seen {
				made.comments = trimmed(pending)
			} else {
				got.header = trimmed(pending)
			}
			seen, pending = true, nil
			got.entries = append(got.entries, made)
		}
	}
	got.footer = trimmed(pending)
	return got
}

// stems is the file name, before .game, each key's lines are grouped
// into when the key has one name for all of them. a key not here is
// grouped by the first word of each line.
var stems = map[string]string{
	"stack": "members", "include": "stacks", "var": "vars", "omit": "paths",
	"exclude": "paths", "patches": "dirs", "gpu": "packages",
	"sweep": "allow",
}

// plain is a file name made of a word: lowercase, with only letters,
// digits, dots, dashes and underscores, and no dot or dash first.
func plain(word, fallback string) string {
	var name strings.Builder
	for _, char := range strings.ToLower(word) {
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' ||
			strings.ContainsRune("._-", char) {
			name.WriteRune(char)
		}
	}
	made := strings.TrimLeft(name.String(), ".-")
	if made == "" {
		return fallback
	}
	return made[:min(len(made), longest)]
}

// longest is the most characters of a name a file name keeps.
const longest = 60

// stemOf is the file name, before .game, the line goes in.
func stemOf(one setting) string {
	if stem, held := stems[one.key]; held {
		return stem
	}
	word, _ := firstWord(one.rest)
	switch one.key {
	case "lint":
		if word == "allow" {
			return "allow"
		}
		return "rules"
	case "cover":
		if word == "allow" {
			return "allow"
		}
		return "floor"
	}
	return plain(word, one.key)
}

// repeated is whether the reader would cut the key's words off the line
// it is given, and so read it as something else.
func repeated(one setting) bool {
	_, again := cutWords(one.rest, []string{one.key})
	return again
}

// bucket is the lines of one key, in the order they were said, with the
// name each would be grouped under.
type bucket struct {
	key   string
	lines []setting
}

// inOrder is whether grouping the lines by their stems, in byte order of
// the file names, gives them back in the order they were said.
func inOrder(lines []setting) bool {
	var names []string
	for _, one := range lines {
		name := stemOf(one) + game5File
		if names == nil || names[count.Last(len(names))] != name {
			if slices.Contains(names, name) {
				return false
			}
			names = append(names, name)
		}
	}
	return slices.IsSorted(names)
}

// files is the file each line of the bucket goes in, by name under the
// bucket's folder: the stem, or the stem with the run it is in numbered
// when grouping by stem would change the order.
func (list bucket) files() []string {
	files := make([]string, len(list.lines))
	grouped := inOrder(list.lines)
	run, last := count.Nothing, ""
	runs := count.Nothing
	if !grouped {
		runs = len(runsOf(list.lines))
	}
	for i, one := range list.lines {
		stem := stemOf(one)
		if grouped {
			files[i] = stem + game5File
			continue
		}
		if stem != last {
			run++
		}
		last = stem
		width := max(len(strconv.Itoa(runs)), count.Next(count.One))
		files[i] = fmt.Sprintf("%0*d-%s%s", width, run, stem, game5File)
	}
	return files
}

// runsOf is the lines cut where the stem changes.
func runsOf(lines []setting) []string {
	var runs []string
	for i, one := range lines {
		first := i == count.First
		if first || stemOf(lines[count.Last(i)]) != stemOf(one) {
			runs = append(runs, stemOf(one))
		}
	}
	return runs
}

// body is the text of a file: each setting with the comments above it,
// a blank line before any that has comments.
type body struct {
	header, footer []string
	rows           []row
}

// row is one setting in a file and the comments directly above it.
type row struct {
	comments []string
	text     string
}

// String is the file's text.
func (file body) String() string {
	var out []string
	if count.Positive(len(file.header)) {
		out = append(out, file.header...)
	}
	for _, one := range file.rows {
		if count.Positive(len(out)) &&
			count.Positive(len(one.comments)) {
			out = append(out, "")
		}
		out = append(out, one.comments...)
		out = append(out, one.text)
	}
	if count.Positive(len(file.footer)) {
		if count.Positive(len(out)) {
			out = append(out, "")
		}
		out = append(out, file.footer...)
	}
	return strings.Join(out, "\n") + "\n"
}

// layout is what each file of the Game5 holds, by its slash path.
type layout map[string]*body

// put adds a setting to the file at rel.
func (files layout) put(rel string, one row) {
	if files[rel] == nil {
		files[rel] = &body{}
	}
	files[rel].rows = append(files[rel].rows, one)
}

// lay puts every setting in the file its key and words say.
func (got sections) lay() layout {
	files := layout{}
	files[projectFile] = &body{header: got.header, footer: got.footer}
	kept := map[string][]setting{}
	var keys []string
	for _, one := range got.entries {
		if _, folder := FolderFor(one.key); !folder {
			files.put(projectFile, row{one.comments, one.line})
			continue
		}
		if _, held := kept[one.key]; !held {
			keys = append(keys, one.key)
		}
		kept[one.key] = append(kept[one.key], one)
	}
	for _, key := range keys {
		files.fill(bucket{key: key, lines: kept[key]})
	}
	if len(files[projectFile].rows) == count.Nothing &&
		len(got.header)+len(got.footer) == count.Nothing {
		delete(files, projectFile)
	}
	return files
}

// fill puts a key's lines in its folder, or whole in a file of the key's
// name at the top when the reader would cut any of them.
func (files layout) fill(list bucket) {
	if slices.ContainsFunc(list.lines, repeated) {
		for _, one := range list.lines {
			files.put(list.key+game5File,
				row{one.comments, one.line})
		}
		return
	}
	folder, _ := FolderFor(list.key)
	for i, name := range list.files() {
		one := list.lines[i]
		files.put(path.Join(folder, name), row{one.comments, one.rest})
	}
}

// Convert is the Game5 the repository's .game becomes. it reads only the
// .game, under the repository, and writes nothing. a .game that does not
// read is refused, and so is a repository that has a Game5 already.
func Convert(repo string) (Conversion, error) {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return Conversion{}, err
	}
	defer root.Close()
	if saysSettings(root) {
		return Conversion{}, ErrConverted
	}
	raw, err := root.ReadFile(".game")
	if err != nil {
		return Conversion{}, err
	}
	var cfg Config
	where := filepath.Join(repo, ".game")
	err = cfg.Parse(strings.NewReader(string(raw)), where, noHome, false)
	if err != nil {
		return Conversion{}, err
	}
	got := cut(string(raw))
	files := got.lay()
	var done Conversion
	done.Dropped, done.source = got.dropped, string(raw)
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		file := files[rel]
		made := Made{Path: path.Join(Game5, rel), Text: file.String(),
			Settings: len(file.rows)}
		done.Files = append(done.Files, made)
	}
	return done, nil
}

// Write puts the conversion's files in the repository, in a Game5 that
// must not be there yet. it writes only under the repository.
func (done Conversion) Write(repo string) error {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return err
	}
	defer root.Close()
	if saysSettings(root) {
		return ErrConverted
	}
	if err := root.MkdirAll(Game5, 0o755); err != nil {
		return err
	}
	for _, made := range done.Files {
		err := root.MkdirAll(path.Dir(made.Path), 0o755)
		if err != nil {
			return err
		}
		if err := create(root, made); err != nil {
			return err
		}
	}
	return nil
}

// compared is one thing a Config holds, by its field's name, as what
// two configs are compared on.
var compared = []struct {
	field string
	get   func(Config) any
}{
	{"author", func(c Config) any { return c.author }},
	{"words", func(c Config) any { return c.words }},
	{"name", func(c Config) any { return c.name }},
	{"projects", func(c Config) any { return c.projects }},
	{"exclude", func(c Config) any { return c.exclude }},
	{"omit", func(c Config) any { return c.omit }},
	{"sweepAllow", func(c Config) any { return c.sweepAllow }},
	{"license", func(c Config) any { return c.license }},
	{"licenseFromProject", func(c Config) any { return c.licenseFromProject }},
	{"lint", func(c Config) any { return c.lint }},
	{"targets", func(c Config) any { return c.targets }},
	{"runs", func(c Config) any { return c.runs }},
	{"needs", func(c Config) any { return c.needs }},
	{"wants", func(c Config) any { return c.wants }},
	{"stack", func(c Config) any { return c.stack }},
	{"includes", func(c Config) any { return c.includes }},
	{"patches", func(c Config) any { return c.patches }},
	{"gpu", func(c Config) any { return c.gpu }},
	{"theirs", func(c Config) any { return c.theirs }},
	{"set", func(c Config) any { return c.set }},
	{"rapidChecks", func(c Config) any { return c.rapidChecks }},
	{"gomaxprocs", func(c Config) any { return c.gomaxprocs }},
	{"timeout", func(c Config) any { return c.timeout }},
	{"lanes", func(c Config) any { return c.lanes }},
	{"floor", func(c Config) any { return c.floor.percent }},
	{"own", func(c Config) any { return c.own.percent }},
	{"coverAllow", func(c Config) any { return c.coverAllow }},
	{"vars", func(c Config) any { return c.vars }},
	{"hooks", func(c Config) any { return c.hooks }},
}

// notCompared is the fields of a Config that two configs of one
// repository may differ in: what names a file, what is derived, the
// game line, which a Game5 does not carry, and the scope, which is where
// the person stood and no setting.
var notCompared = []string{
	"named", "namedBy", "dotfile", "minGame", "asksGame", "askedBy",
	"warnings", "scope",
}

// Differences is what two configs say differently, one line to a field,
// as the field's name and what each holds. nothing is said for what names
// a file, and nothing for the game line.
func Differences(one, other Config) []string {
	var said []string
	for _, field := range compared {
		a, b := field.get(one), field.get(other)
		if !equal(a, b) {
			said = append(said, fmt.Sprintf("%s: %v, then %v",
				field.field, a, b))
		}
	}
	return said
}

// Compare reads the repository's .game, and its Game5, each on its own,
// and says what they differ in. a Game5 that does not read is one
// difference. a .game that does not read is an error.
func Compare(repo string) ([]string, error) {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := root.ReadFile(".game")
	if err != nil {
		return nil, err
	}
	return compareText(repo, string(raw))
}

// Verify is Compare for the .game the conversion was made from, which it
// does not read again. what cannot be read is a difference.
func (done Conversion) Verify(repo string) []string {
	said, err := compareText(repo, done.source)
	if err != nil {
		return []string{err.Error()}
	}
	return said
}

// compareText is what the .game of this text and the repository's Game5
// differ in.
func compareText(repo, game string) ([]string, error) {
	var whole, split Config
	where := filepath.Join(repo, ".game")
	err := whole.Parse(strings.NewReader(game), where, noHome, false)
	if err != nil {
		return nil, err
	}
	if err := split.foldGame5(repo, noHome); err != nil {
		return []string{Game5 + " does not read: " + err.Error()}, nil
	}
	return Differences(whole, split), nil
}

// equal is whether two things a config holds are the same value.
func equal(one, other any) bool { return reflect.DeepEqual(one, other) }

// create writes one file of a conversion, and only where no file is: a
// file that appeared since the conversion was planned is somebody's, and
// is ErrConverted, not written over.
func create(root *os.Root, made Made) error {
	file, err := root.OpenFile(made.Path,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %s", ErrConverted, made.Path)
	}
	if err != nil {
		return err
	}
	_, err = file.WriteString(made.Text)
	return errors.Join(err, file.Close())
}
