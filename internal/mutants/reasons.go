package mutants

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// besideDir is where reasons beside their code live, from the root: a
// file per source file, named for it. people write it; it is committed.
var besideDir = filepath.Join(config.Game5, "testing", "mutants")

// the names a reasons file is known by, defined here: one beside its
// code ends in .game, for the source file's .go.
const (
	besideExt = ".game"
	sourceExt = ".go"
	rootFile  = ".mutants"
)

// letting is the reasons read so far, the file each came from, and what
// the reading had to warn of.
type letting struct {
	letBy    map[string]string
	from     map[string]string
	warnings []string
}

// reasons is every reason the run lets a survivor by: .mutants, then
// each file beside its code. A reason given twice stands once. A file
// whose source is gone is not read. Both are warned of.
//
// With git, each reason beside its code is checked for staleness, and
// that is warned of too. A line that is not NAME :: WHY is refused.
func reasons(root string, git repo.Runner) (map[string]string, []string,
	error) {
	read, err := readReasons(root, git)
	if err != nil {
		return nil, nil, err
	}
	return read.letBy, read.warnings, nil
}

// readReasons is reasons with the file each reason was read from, which
// is .mutants for those that came from it.
func readReasons(root string, git repo.Runner) (*letting, error) {
	letBy, err := equivalents(filepath.Join(root, rootFile))
	if err != nil {
		return nil, err
	}
	read := &letting{letBy: letBy, from: map[string]string{}}
	for name := range letBy {
		read.from[name] = rootFile
	}
	files, err := besideFiles(root)
	if err != nil {
		return nil, err
	}
	for _, rel := range files {
		if err := read.beside(root, rel, git); err != nil {
			return nil, err
		}
	}
	slices.Sort(read.warnings)
	return read, nil
}

// besideFiles is every reasons file beside its code, from the root, in
// path order. no folder gives none.
func besideFiles(root string) ([]string, error) {
	var found []string
	walk := func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(path, besideExt) {
			// the path is under the root the walk began at
			rel, _ := filepath.Rel(root, path)
			found = append(found, rel)
		}
		return nil
	}
	err := filepath.WalkDir(filepath.Join(root, besideDir), walk)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return found, err
}

// sourceOf is the source file a reasons file beside its code is for.
func sourceOf(rel string) string {
	// the file is under besideDir, as besideFiles found it
	under, _ := filepath.Rel(besideDir, rel)
	return filepath.ToSlash(strings.TrimSuffix(under, besideExt) +
		sourceExt)
}

// qualified is a name with its source file's path before it, as the
// report prints it, whether or not the line said the path.
func qualified(source, name string) string {
	if strings.HasPrefix(name, source+" ") {
		return name
	}
	return source + " " + name
}

// beside reads one reasons file beside its code into what is read, and
// warns of a source gone, a reason given twice and a stale reason.
func (read *letting) beside(root, rel string, git repo.Runner) error {
	source := sourceOf(rel)
	if _, err := os.Stat(filepath.Join(root, source)); err != nil {
		read.warn("%s: %s is gone, so its reasons are not read; move "+
			"or remove the file", rel, source)
		return nil
	}
	found, err := equivalents(filepath.Join(root, rel))
	if err != nil {
		return err
	}
	for name, why := range found {
		name = qualified(source, name)
		if was, said := read.from[name]; said {
			read.warn("%s and %s both give a reason for %s; it "+
				"stands once, as %s gives it", was, rel, name,
				was)
			continue
		}
		read.letBy[name], read.from[name] = why, rel
	}
	if git != nil {
		check := staleness{root: root, rel: rel, source: source,
			git: git, then: map[string]string{}}
		read.warnings = append(read.warnings, check.check()...)
	}
	return nil
}

// warn keeps one warning.
func (read *letting) warn(format string, args ...any) {
	read.warnings = append(read.warnings, fmt.Sprintf(format, args...))
}

// staleness is the check of one reasons file beside its code: each
// line's commit, by git blame, and the source as it was at each.
type staleness struct {
	root, rel, source string
	git               repo.Runner
	then              map[string]string
}

// uncommitted is the commit git blame gives a line not yet committed,
// defined by git as forty zeros.
var uncommitted = strings.Repeat("0", 40)

// commitName is a commit's name as git prints it in full: forty hex
// digits, or sixty-four in a repository of sha-256, defined by git.
var commitName = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// check is a warning for each reason whose function has changed since
// the commit that last wrote its line, or one saying git could not
// tell.
func (check staleness) check() []string {
	blamed, err := check.git.Run(check.root, "", nil,
		[]string{"blame", "--porcelain", "--", check.rel})
	if err != nil {
		return []string{fmt.Sprintf("%s: whether its reasons are "+
			"stale is not known: git blame: %v", check.rel, err)}
	}
	// the source is there: beside found it before reading the file
	now, _ := os.ReadFile(filepath.Join(check.root, check.source))
	var stale []string
	for _, line := range blamedLines(blamed) {
		function, ok := functionNamed(line.text)
		if !ok || line.commit == uncommitted {
			continue
		}
		if textOf(check.at(line.commit), function) ==
			textOf(string(now), function) {
			continue
		}
		stale = append(stale, fmt.Sprintf("%s:%d: stale: %s has "+
			"changed since %.12s wrote this reason; it still "+
			"stands, but read it again", check.rel, line.number,
			function, line.commit))
	}
	return stale
}

// at is the source file as it was at that commit, or nothing when it
// was not there.
func (check staleness) at(commit string) string {
	if source, seen := check.then[commit]; seen {
		return source
	}
	shown, err := check.git.Run(check.root, "", nil,
		[]string{"show", commit + ":" + check.source})
	if err != nil {
		shown = ""
	}
	check.then[commit] = shown
	return shown
}

// blamed is one line of a file as git blame gives it: the commit that
// last wrote it, its number and its text.
type blamed struct {
	commit string
	number int
	text   string
}

// the fields of a git blame --porcelain header, as git defines them:
// the commit, the line's number in the commit, its number now.
const (
	commitField = 0
	finalField  = 2
	headerWords = 3
)

// blamedLines reads git blame --porcelain: a header naming the commit
// and the line's number, then lines of facts, then the line's text after
// a tab.
func blamedLines(porcelain string) []blamed {
	var out []blamed
	var at blamed
	for line := range strings.SplitSeq(porcelain, "\n") {
		if text, isText := strings.CutPrefix(line, "\t"); isText {
			at.text = text
			out = append(out, at)
			continue
		}
		words := strings.Fields(line)
		if len(words) < headerWords ||
			!commitName.MatchString(words[commitField]) {
			continue
		}
		at.commit = words[commitField]
		// git writes the number in decimal
		at.number, _ = strconv.Atoi(words[finalField])
	}
	return out
}

// functionNamed is the function a reason line names: the name runs to
// " :: ", and the function is the word before its first ": ". false for
// a blank line or a comment.
func functionNamed(line string) (string, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", false
	}
	name, _, _ := strings.Cut(line, " :: ")
	head, _, found := strings.Cut(name, ": ")
	if !found {
		return "", false
	}
	words := strings.Fields(head)
	return words[count.Last(len(words))], true
}

// textOf is the text of every function of that name in the source, or,
// for package, of everything that is not a function. a source that does
// not parse is its own text, so any change to it shows.
func textOf(source, function string) string {
	file, err := parser.ParseFile(token.NewFileSet(), "", source,
		parser.SkipObjectResolution)
	if err != nil {
		return source
	}
	var out strings.Builder
	for _, declared := range file.Decls {
		decl, isFunc := declared.(*ast.FuncDecl)
		mine := isFunc && decl.Name.Name == function ||
			!isFunc && function == "package"
		if mine {
			from, to := declared.Pos()-file.FileStart,
				declared.End()-file.FileStart
			out.WriteString(source[from:to] + "\n")
		}
	}
	return out.String()
}
