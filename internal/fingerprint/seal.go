package fingerprint

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/seal"
)

// SealFolder is where each package's sealed entry is kept, under the
// repository: one folder for each import path, with one file in it.
const SealFolder = config.Game5 + "/testing/fingerprints"

// sealFile is the name of the one file in a package's folder.
const sealFile = "entry.game"

// ignoreFile is the name of the file that keeps the entries out of the
// project's own history, and what it says.
const (
	ignoreFile = ".gitignore"
	ignoreBody = "*\n"
)

// Entry is what is known of one package's tests at one key: the sha256
// of everything that decides their result, and the results. it is kept
// in a file in game's format, a name and its words on each line, with the
// seal (internal/seal) as the file's last line.
//
// an entry that is not sealed and unchanged is not trusted.
type Entry struct {
	// Package is the import path.
	Package string
	// Key is the package's test key (internal/keys), its Sum.
	Key string
	// Statements and Covered are the cover profile's counts.
	Statements, Covered int
}

// the names of the lines of an entry.
const (
	namePackage = "package"
	nameKey     = "key"
	nameCounts  = "counts"
)

// countFields is how many coverage numbers a current entry holds.
const countFields = 2

// Text is the entry as the body of its file, before it is sealed.
func (entry Entry) Text() string {
	return fmt.Sprintf("# a package's tests at one key; see "+
		"doc/game5-fingerprint.md\n%s %s\n%s %s\n%s %d %d\n",
		namePackage, entry.Package, nameKey, entry.Key, nameCounts,
		entry.Statements, entry.Covered)
}

// errEntry is a file that is sealed and unchanged but not an entry.
var errEntry = errors.New("not an entry")

// parseEntry reads the body of an entry's file.
func parseEntry(body string) (Entry, error) {
	var entry Entry
	for _, line := range strings.Split(body, "\n") {
		name, rest, _ := strings.Cut(line, " ")
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case name == namePackage:
			entry.Package = rest
		case name == nameKey:
			entry.Key = rest
		case name == nameCounts:
			if err := entry.countsFrom(rest); err != nil {
				return Entry{}, err
			}
		default:
			return Entry{}, fmt.Errorf("%w: line %q", errEntry, line)
		}
	}
	if entry.Package == "" || entry.Key == "" {
		return Entry{}, fmt.Errorf("%w: no package or key", errEntry)
	}
	return entry, nil
}

// countsFrom reads the words of a counts line.
func (entry *Entry) countsFrom(words string) error {
	fields := strings.Fields(words)
	// Version 1 appended two inferred test counts. Only coverage is reused.
	if len(fields) != countFields && len(fields) != 4 {
		return fmt.Errorf("%w: counts %q", errEntry, words)
	}
	numbers := make([]int, len(fields))
	for at, field := range fields {
		number, err := strconv.Atoi(field)
		if err != nil || number < 0 {
			return fmt.Errorf("%w: counts %q", errEntry, words)
		}
		numbers[at] = number
	}
	entry.Statements, entry.Covered = numbers[0], numbers[1]
	if entry.Covered > entry.Statements {
		return fmt.Errorf("%w: counts %q", errEntry, words)
	}
	return nil
}

// Store keeps sealed entries under SealFolder, through an os.Root on the
// repository, so nothing is read or written outside it.
type Store struct {
	root    *os.Root
	session string
}

// OpenStore opens the repository's store and creates nothing: a
// repository with no entries has none to read. session, when not empty,
// is the session line the seals made through it carry.
func OpenStore(dir, session string) (*Store, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Store{root: root, session: session}, nil
}

// Close closes the store's root.
func (store *Store) Close() error {
	return store.root.Close()
}

// locate is where a package's entry is, relative to the repository.
func locate(pkg string) string {
	return path.Join(SealFolder, pkg, sealFile)
}

// errWrongPackage is an entry filed under another package's name.
var errWrongPackage = errors.New("filed for another package")

// Get is the entry filed for a package, and whether there is one. a file
// that cannot be read, is not sealed, has changed since it was sealed, is
// not an entry or names another package is an error that names the
// package and says which: it is not an entry, and the package runs.
func (store *Store) Get(pkg string) (Entry, bool, error) {
	body, err := store.root.ReadFile(locate(pkg))
	if errors.Is(err, fs.ErrNotExist) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, fmt.Errorf("%s: %w", pkg, err)
	}
	if state := seal.Check(string(body)); state != seal.Unchanged {
		return Entry{}, false, fmt.Errorf("%s: entry is %s", pkg, state)
	}
	entry, err := parseEntry(seal.Body(string(body)))
	if err == nil && entry.Package != pkg {
		err = errWrongPackage
	}
	if err != nil {
		return Entry{}, false, fmt.Errorf("%s: %w", pkg, err)
	}
	return entry, true, nil
}

// Put files the entry, sealed, whole or not at all: it is written to a
// temporary name in the package's folder and renamed over the old entry.
// the first Put makes SealFolder keep itself out of the project's history.
func (store *Store) Put(entry Entry) error {
	folder := path.Dir(locate(entry.Package))
	if err := store.root.MkdirAll(folder, folderMode); err != nil {
		return fmt.Errorf("%s: %w", entry.Package, err)
	}
	err := store.ignoreHistory()
	if err != nil {
		return err
	}
	sealed := seal.Seal(entry.Text(), store.session)
	temporary := path.Join(folder, sealFile+".tmp")
	err = store.root.WriteFile(temporary, []byte(sealed), fileMode)
	if err == nil {
		err = store.root.Rename(temporary, locate(entry.Package))
	}
	if err != nil {
		return fmt.Errorf("%s: %w", entry.Package, err)
	}
	return nil
}

// ignoreHistory writes the folder's .gitignore if it is not there.
func (store *Store) ignoreHistory() error {
	name := path.Join(SealFolder, ignoreFile)
	if _, err := store.root.Lstat(name); err == nil {
		return nil
	}
	return store.root.WriteFile(name, []byte(ignoreBody), fileMode)
}
