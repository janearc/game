// Package keys makes the key of a package's test result: a hash of
// everything that decides it, so a result is kept under its key and
// given back while the key holds. doc/game5-keys.md says what the
// inputs are and are not.
package keys

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"slices"
	"strconv"
	"strings"
)

// Kind says what sort of thing an input is.
type Kind int

// The kinds, in the order inputs are sorted. A kind's number is kept in
// the evidence files: a new kind goes at the end, and none changes
// its number.
const (
	GoVersion Kind = iota
	Flag
	Rapid
	Source
	Embed
	Testdata
	Module
	Environ
	Build
)

var kindNames = []string{
	"GoVersion", "Flag", "Rapid", "Source",
	"Embed", "Testdata", "Module", "Environ", "Build",
}

// String is the kind's name, as Moved prints it.
func (kind Kind) String() string {
	return kindNames[kind]
}

// Input is one thing that decides a result: what it is, which one, and
// the sha256 of it in hex.
type Input struct {
	Kind         Kind
	Name, Digest string
}

// String is how a person is told an input moved: its kind and name.
func (in Input) String() string {
	return in.Kind.String() + " " + in.Name
}

// id is what names an input across two keys.
type id struct {
	kind Kind
	name string
}

// id is the input as another key names it.
func (in Input) id() id { return id{in.Kind, in.Name} }

// Key is the key of one package's test result.
type Key struct {
	// Package is the import path.
	Package string
	// Inputs are sorted by kind, then name.
	Inputs []Input
	// Sum is the sha256 over the package and the inputs, in hex.
	Sum string
}

// Asked is what the caller says about how the tests are run.
type Asked struct {
	// Flags are the words game gives go test, in order.
	Flags []string
	// RapidChecks is rapid's count of checks.
	RapidChecks int
	// Environ names the variables whose values decide a result.
	Environ []string
	// Getenv reads one: its value and whether it is set. Nil reads this
	// process's environment.
	Getenv func(string) (string, bool)
}

// digest is the sha256 of a string, in hex.
func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// put writes a word to the hash with its length, so two lists of words
// that join alike do not hash alike.
func put(h hash.Hash, word string) {
	fmt.Fprintf(h, "%d:%s", len(word), word)
}

// words is the digest of a list of words, in order.
func words(list []string) string {
	h := sha256.New()
	for _, word := range list {
		put(h, word)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// order sorts inputs by kind, then name.
func order(inputs []Input) {
	slices.SortFunc(inputs, func(a, b Input) int {
		if a.Kind != b.Kind {
			return int(a.Kind) - int(b.Kind)
		}
		return strings.Compare(a.Name, b.Name)
	})
}

// sum is the key's Sum.
func sum(pkg string, inputs []Input) string {
	h := sha256.New()
	put(h, pkg)
	for _, in := range inputs {
		put(h, strconv.Itoa(int(in.Kind)))
		put(h, in.Name)
		put(h, in.Digest)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Moved is the inputs of key that old lacks or has differently, and
// old's that key lacks: what to tell a person changed.
func (key Key) Moved(old Key) []Input {
	was := digests(old)
	now := digests(key)
	var moved []Input
	for _, in := range key.Inputs {
		if digest, ok := was[in.id()]; !ok || digest != in.Digest {
			moved = append(moved, in)
		}
	}
	for _, in := range old.Inputs {
		if _, ok := now[in.id()]; !ok {
			moved = append(moved, in)
		}
	}
	order(moved)
	return moved
}

// digests maps each of a key's inputs to its digest.
func digests(key Key) map[id]string {
	got := map[id]string{}
	for _, in := range key.Inputs {
		got[in.id()] = in.Digest
	}
	return got
}

// Unversioned is whether the input is a linked module outside the tree
// that no version names: edits there move no key, so a result kept
// under a key that holds one cannot be trusted to be current.
func (in Input) Unversioned() bool {
	return in.Kind == Module && strings.HasSuffix(in.Name, unversioned)
}

// Unversioned is whether any input of the key is Unversioned.
func (key Key) Unversioned() bool {
	return slices.ContainsFunc(key.Inputs, Input.Unversioned)
}
