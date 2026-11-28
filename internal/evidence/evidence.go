// Package evidence keeps the results of tests, one record per key, in
// the project's .game5/testing. doc/game5-evidence.md says what it
// keeps and the rules it keeps them by.
package evidence

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
)

// results is where records are filed, under the repository.
const results = config.Game5 + "/testing/results"

// ResultsFolder is where records and outcomes are filed, under the
// repository, for a caller that says where.
const ResultsFolder = results

// ending is the end of a record's file name.
const ending = ".json"

// ignoreFile is the file that keeps a folder out of git, and ignoreText
// what it holds: everything beside it, itself too.
const (
	ignoreFile = ".gitignore"
	ignoreText = "*\n"
)

// folders is the folders of .game5/testing that Ignore may mark.
var folders = []string{"results", "coverage", "ast"}

// Record is the result of one run of one package's tests, under the
// key of everything that decided it.
type Record struct {
	// Key is kept with its inputs, so what moved can be said.
	Key keys.Key
	// Passed is whether the tests passed.
	Passed bool
	// Seconds is what the run cost, run fresh.
	Seconds float64
	// Coverage is percent of statements; negative is unknown.
	Coverage float64
	// Go is the go version that ran it.
	Go string
	// When is when it ran, as the caller says.
	When time.Time
}

// Warning is a file in the store that is not a result: what it is and
// what is wrong with it. it is an error to return and never to print.
type Warning struct {
	path string
	says string
}

// Path is the file, under the repository.
func (warning Warning) Path() string { return warning.path }

// Says is what is wrong with the file.
func (warning Warning) Says() string { return warning.says }

// Error is the warning as file: says.
func (warning Warning) Error() string {
	return warning.path + ": " + warning.says
}

// IsWarning is whether err is a Warning, or several joined, and
// nothing else: a thing to show, not a thing to stop on.
func IsWarning(err error) bool {
	if err == nil {
		return false
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, one := range many.Unwrap() {
			if !IsWarning(one) {
				return false
			}
		}
		return true
	}
	var warning Warning
	return errors.As(err, &warning)
}

// Store is the records of one repository.
type Store struct {
	root *os.Root
}

// Open opens the store of the repository. it creates nothing.
func Open(repo string) (*Store, error) {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

// Close closes the repository.
func (store *Store) Close() error {
	return store.root.Close()
}

// Root is the repository as the store opened it, for a caller that must
// read it the same way. Close closes it.
func (store *Store) Root() *os.Root {
	return store.root
}

// input is an input as it is written: its kind by number.
type input struct {
	Kind   int
	Name   string
	Digest string
}

// file is a record as it is written.
type file struct {
	Package  string
	Sum      string
	Inputs   []input
	Passed   bool
	Seconds  float64
	Coverage float64
	Go       string
	When     time.Time
}

// encode is a record as the bytes of its file, inputs sorted.
func encode(rec Record) ([]byte, error) {
	inputs := slices.Clone(rec.Key.Inputs)
	slices.SortFunc(inputs, func(a, b keys.Input) int {
		return cmp.Or(
			cmp.Compare(a.Kind, b.Kind),
			strings.Compare(a.Name, b.Name),
		)
	})
	written := file{
		Package: rec.Key.Package, Sum: rec.Key.Sum,
		Passed: rec.Passed, Seconds: rec.Seconds,
		Coverage: rec.Coverage, Go: rec.Go, When: rec.When,
	}
	if inputs != nil {
		written.Inputs = make([]input, len(inputs))
	}
	for i, in := range inputs {
		written.Inputs[i] = input{int(in.Kind), in.Name, in.Digest}
	}
	raw, err := json.MarshalIndent(written, "", "\t")
	return append(raw, '\n'), err
}

// decode is the record a file's bytes hold.
func decode(raw []byte) (Record, error) {
	var read file
	if err := json.Unmarshal(raw, &read); err != nil {
		return Record{}, err
	}
	rec := Record{
		Key:    keys.Key{Package: read.Package, Sum: read.Sum},
		Passed: read.Passed, Seconds: read.Seconds,
		Coverage: read.Coverage, Go: read.Go, When: read.When,
	}
	if read.Inputs != nil {
		rec.Key.Inputs = make([]keys.Input, len(read.Inputs))
	}
	for i, in := range read.Inputs {
		rec.Key.Inputs[i] = keys.Input{
			Kind: keys.Kind(in.Kind), Name: in.Name,
			Digest: in.Digest,
		}
	}
	return rec, nil
}

// folder is where a package's records are, and whether the import path
// can be a folder under the repository.
func folder(pkg string) (string, error) {
	return under(results, pkg)
}

// under is a package's folder under base, and whether the import path
// can be a folder under the repository.
func under(base, pkg string) (string, error) {
	if pkg == "." || !fs.ValidPath(pkg) || strings.Contains(pkg, `\`) {
		return "", fmt.Errorf("evidence: %q is not an import path", pkg)
	}
	return path.Join(base, pkg), nil
}

// name is where a record is filed.
func name(pkg, sum string) (string, error) {
	dir, err := folder(pkg)
	if err != nil {
		return "", err
	}
	if !isSum(sum) {
		return "", fmt.Errorf("evidence: %q is not a sum", sum)
	}
	return path.Join(dir, sum+ending), nil
}

// isSum is whether a word can be a sum: hex, and something.
func isSum(sum string) bool {
	_, err := hex.DecodeString(sum)
	return err == nil && sum != ""
}

// Put files a record under its key. a key already filed is left as it
// is, and that is not an error, with one exception: a failure replaces
// a filed pass, and nothing replaces a filed failure. a filed record
// that cannot be read is replaced.
//
// a pass is written only where no file is, so a failure filed between
// the look and the write is left. a pass over a record that cannot be
// read is the one pass that replaces.
func (store *Store) Put(rec Record) error {
	where, err := name(rec.Key.Package, rec.Key.Sum)
	if err != nil {
		return err
	}
	raw, err := encode(rec)
	if err != nil {
		return err
	}
	have, filed, err := store.Get(rec.Key.Package, rec.Key.Sum)
	if err != nil && !IsWarning(err) {
		return err
	}
	if filed && (!have.Passed || rec.Passed) {
		return nil
	}
	if err := store.Ignore("results"); err != nil {
		return err
	}
	return store.place(where, raw, rec.Passed, err != nil)
}

// place files a record's bytes: a pass only where there is no file,
// unless the file there cannot be read, and anything else in place of
// what is there.
func (store *Store) place(where string, raw []byte, passed,
	damaged bool) error {
	if passed && !damaged {
		return store.create(where, raw)
	}
	return store.write(where, raw)
}

// Ignore marks a folder of .game5/testing, one of results, coverage and
// ast, as out of git: a .gitignore holding * is written in it, unless
// one is there. the project's own .gitignore is not read or changed.
func (store *Store) Ignore(folder string) error {
	if !slices.Contains(folders, folder) {
		return fmt.Errorf("evidence: %q is not a folder of testing",
			folder)
	}
	where := path.Join(config.Game5, "testing", folder, ignoreFile)
	_, err := store.root.Lstat(where)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return store.write(where, []byte(ignoreText))
}

// stage writes the bytes to a temporary name in the folder of where,
// and gives that name, which is empty when no file was made. the
// folder is made if it is not there. a temporary file that was made
// is the caller's to remove, whatever the error.
func (store *Store) stage(where string, raw []byte) (string, error) {
	dir := path.Dir(where)
	if err := store.root.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	var temp string
	var out *os.File
	for {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return "", err
		}
		temp = path.Join(dir, ".tmp-"+hex.EncodeToString(nonce[:]))
		var err error
		out, err = store.root.OpenFile(temp,
			os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	_, err := out.Write(raw)
	return temp, errors.Join(err, out.Close())
}

// settle is err with the removal of the temporary file, if one was
// made, joined to it.
func (store *Store) settle(temp string, err error) error {
	if temp == "" {
		return err
	}
	return errors.Join(err, store.root.Remove(temp))
}

// write makes a file whole or not at all, in place of what is there:
// the bytes go to a temporary name beside it, which is then renamed.
func (store *Store) write(where string, raw []byte) error {
	temp, err := store.stage(where, raw)
	if err == nil {
		err = store.root.Rename(temp, where)
	}
	if err != nil {
		return store.settle(temp, err)
	}
	return nil
}

// create makes a file whole or not at all, only where there is none:
// the temporary name is hard linked to it, and a link finds a file
// there or does not, as one step. a file there is left as it is and is
// not an error.
func (store *Store) create(where string, raw []byte) error {
	temp, err := store.stage(where, raw)
	if err == nil {
		err = store.root.Link(temp, where)
		if errors.Is(err, fs.ErrExist) {
			err = nil
		}
	}
	return store.settle(temp, err)
}

// Get is the record filed under a package and sum. ok is false when
// there is none; a file there that is not a result is none, and the
// error is a Warning about it.
func (store *Store) Get(pkg, sum string) (Record, bool, error) {
	where, err := name(pkg, sum)
	if err != nil {
		return Record{}, false, err
	}
	rec, err := store.read(where)
	if err == nil && (rec.Key.Package != pkg || rec.Key.Sum != sum) {
		err = Warning{where, "the record is for another key; not used"}
	}
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return Record{}, false, err
	}
	return rec, true, nil
}

// read is the record in a file, or the Warning that it is not one.
func (store *Store) read(where string) (Record, error) {
	raw, err := store.plain(where)
	if err != nil {
		return Record{}, err
	}
	rec, err := decode(raw)
	if err != nil {
		return Record{}, Warning{where, "not a record (" +
			err.Error() + "); not used"}
	}
	return rec, nil
}

// Latest is the package's record with the newest When; of equal times,
// the one of the larger sum. files that are not records are skipped and
// the error is a Warning for each, with ok still true if any record was
// good. look at ok first.
//
// a mutation result beside a record is not one, and is passed over
// without a warning.
func (store *Store) Latest(pkg string) (Record, bool, error) {
	dir, err := folder(pkg)
	if err != nil {
		return Record{}, false, err
	}
	entries, err := store.entries(dir)
	if err != nil {
		return Record{}, false, err
	}
	var best Record
	var found bool
	var warned []error
	for _, entry := range entries {
		sum, isRecord := strings.CutSuffix(entry, ending)
		if !isRecord || isMutation(entry) {
			continue
		}
		if !isSum(sum) {
			warned = append(warned, Warning{
				path.Join(dir, entry),
				"not named for a sum; not used",
			})
			continue
		}
		rec, ok, err := store.Get(pkg, sum)
		if err != nil {
			warned = append(warned, err)
		}
		if ok && (!found || newer(rec, best)) {
			best, found = rec, true
		}
	}
	return best, found, errors.Join(warned...)
}

// newer is whether one record is later than another, by When and then
// by sum.
func newer(one, other Record) bool {
	return cmp.Or(
		one.When.Compare(other.When),
		strings.Compare(one.Key.Sum, other.Key.Sum),
	) > count.Nothing
}

// entries is the names in a folder of the repository, none if it is
// not there.
func (store *Store) entries(dir string) ([]string, error) {
	handle, err := store.root.Open(dir)
	if err != nil {
		return nil, absent(err)
	}
	defer handle.Close()
	names, err := handle.Readdirnames(-count.One)
	return names, err
}

// absent is nil for a thing that is not there, and the error otherwise.
func absent(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// kept is the folders of .game5/testing that Keep files in: every one
// but results, whose records only Put files.
var kept = []string{"coverage", "ast"}

// keptName is where Keep files a package's sum under a folder.
func keptName(folder, pkg, sum string) (string, error) {
	dir, err := keptFolder(folder, pkg)
	if err != nil {
		return "", err
	}
	if !isSum(sum) {
		return "", fmt.Errorf("evidence: %q is not a sum", sum)
	}
	return path.Join(dir, sum+ending), nil
}

// keptFolder is a package's folder under one of the kept folders.
func keptFolder(folder, pkg string) (string, error) {
	if !slices.Contains(kept, folder) {
		return "", fmt.Errorf("evidence: %q is not a folder Keep "+
			"files in", folder)
	}
	return under(path.Join(config.Game5, "testing", folder), pkg)
}

// Keep files bytes for a package and sum in coverage or ast, whole or
// not at all, in place of what was filed there. the folder is marked
// out of git first.
func (store *Store) Keep(folder, pkg, sum string, raw []byte) error {
	where, err := keptName(folder, pkg, sum)
	if err != nil {
		return err
	}
	if err := store.Ignore(folder); err != nil {
		return err
	}
	return store.write(where, raw)
}

// Kept is the sums filed for a package in coverage or ast, sorted; none
// when nothing is. a file not named for a sum is passed over.
func (store *Store) Kept(folder, pkg string) ([]string, error) {
	dir, err := keptFolder(folder, pkg)
	if err != nil {
		return nil, err
	}
	entries, err := store.entries(dir)
	var sums []string
	for _, entry := range entries {
		sum, ok := strings.CutSuffix(entry, ending)
		if ok && isSum(sum) {
			sums = append(sums, sum)
		}
	}
	slices.Sort(sums)
	return sums, err
}

// Fetch is the bytes Keep filed for a package and sum. a sum not filed
// is an error that is fs.ErrNotExist.
func (store *Store) Fetch(folder, pkg, sum string) ([]byte, error) {
	where, err := keptName(folder, pkg, sum)
	if err != nil {
		return nil, err
	}
	return store.root.ReadFile(where)
}
