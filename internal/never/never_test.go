package never_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/never"
	"pgregory.net/rapid"
)

// rootUID is the superuser's user id, as unix has defined it.
const rootUID = 0

// shutFile is the mode the hashes and the salt are to have: the owner
// alone.
var shutFile = os.FileMode(0o600)

// place is a made-up home with a never-words list in it, and a game
// directory with the place the hashes go. nothing here is the user's.
type place struct {
	words string
	game  string
}

// setup makes a place whose list holds list; an empty list is no list.
func setup(t testing.TB, list string) place {
	t.Helper()
	at := filepath.Join(t.TempDir(), ".config", "game")
	mkdir(t, at)
	here := place{words: filepath.Join(at, "sweep.words"), game: t.TempDir()}
	if list != "" {
		write(t, here.words, list)
	}
	mkdir(t, here.hashesDir())
	return here
}

// hashesDir is where the hashes are written.
func (here place) hashesDir() string {
	return filepath.Join(here.game, "internal", "sweep", "never")
}

// hashes is the hashes baked into the game directory, or none.
func (here place) hashes() string {
	body, _ := os.ReadFile(filepath.Join(here.hashesDir(), "hashes"))
	return string(body)
}

// salt is where the salt is kept: beside the list.
func (here place) salt() string {
	return filepath.Join(filepath.Dir(here.words), "sweep.salt")
}

// bake is never run over this place.
func (here place) bake() (string, error) {
	return never.Bake(here.words, here.game)
}

func write(t testing.TB, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), shutFile); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t testing.TB, path string) {
	t.Helper()
	shutHome := os.FileMode(0o700)
	if err := os.MkdirAll(path, shutHome); err != nil {
		t.Fatal(err)
	}
}

// the list is baked into hashes that hold none of its words, with a salt
// made once and kept beside the list, so baking again is the same bytes.
func TestBakeTheList(t *testing.T) {
	t.Parallel()
	here := setup(t, "# made up\nzorblax\n\nquinta veltrane\n")
	said, err := here.bake()
	if err != nil {
		t.Fatal(err)
	}
	first := here.hashes()
	if !strings.Contains(said, "2 never-words") ||
		strings.Contains(first, "zorblax") ||
		strings.Contains(first, "veltrane") {
		t.Errorf("said %q and baked:\n%s", said, first)
	}
	salt, err := os.Stat(here.salt())
	if err != nil || salt.Mode().Perm() != shutFile {
		t.Errorf("the salt is not kept beside the list, for its owner: %v",
			err)
	}
	if _, err := here.bake(); err != nil || here.hashes() != first {
		t.Error("baking the same list again changed the hashes")
	}
}

// whatever list is drawn, the hashes and what was said hold none of its
// words, there is a line to each word after the salt, and baking again
// is the same bytes.
func TestBakedHashesHoldNoWordAndAreSteady(t *testing.T) {
	t.Parallel()
	words := rapid.SliceOfNDistinct(rapid.StringMatching(`[g-z]{5,10}`),
		1, 8, func(word string) string { return word })
	rapid.Check(t, func(draw *rapid.T) {
		list := words.Draw(draw, "list")
		here := setup(t, strings.Join(list, "\n")+"\n")
		said, err := here.bake()
		first := here.hashes()
		for _, word := range list {
			if strings.Contains(first, word) || strings.Contains(said, word) {
				draw.Fatalf("%q is in what was baked or said", word)
			}
		}
		lines := strings.Split(strings.TrimSpace(first), "\n")
		if err != nil || len(lines) != len(list)+1 {
			draw.Fatalf("err %v, %d lines for %d words", err, len(lines),
				len(list))
		}
		if _, err := here.bake(); err != nil || here.hashes() != first {
			draw.Fatalf("baking again changed the hashes: %v", err)
		}
	})
}

// with no list, existing hashes are kept and the build is refused. a
// fresh tree builds without hashes and refuses to release.
func TestNoListBakesNothing(t *testing.T) {
	t.Parallel()
	here := setup(t, "zorblax\n")
	if _, err := here.bake(); err != nil {
		t.Fatal(err)
	}
	before := here.hashes()
	if err := os.Remove(here.words); err != nil {
		t.Fatal(err)
	}
	_, err := here.bake()
	if err == nil || here.hashes() != before {
		t.Fatalf("missing list: error %v, hashes changed %t", err,
			here.hashes() != before)
	}
	if err := os.Remove(filepath.Join(here.hashesDir(), "hashes")); err != nil {
		t.Fatal(err)
	}
	said, err := here.bake()
	if err != nil {
		t.Fatal(err)
	}
	if here.hashes() != "" || !strings.Contains(said, "refuse to release") {
		t.Errorf("with no list it said %q and left hashes behind", said)
	}
}

// outside game's directory there is nowhere to bake into, and it says
// where to stand.
func TestBakeOutsideGame(t *testing.T) {
	t.Parallel()
	here := setup(t, "zorblax\n")
	_, err := never.Bake(here.words, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "game's directory") {
		t.Errorf("baking outside game was not refused: %v", err)
	}
}

// the salt is sixteen random bytes, written as hex, and the hashes are
// for their owner alone.
func TestTheSaltAndTheHashes(t *testing.T) {
	t.Parallel()
	here := setup(t, "zorblax\n")
	if _, err := here.bake(); err != nil {
		t.Fatal(err)
	}
	salt, err := os.ReadFile(here.salt())
	hexDigits := int(held(t, "salt-hex-digits"))
	digits := strings.TrimSpace(string(salt))
	if err != nil || len(digits) != hexDigits ||
		strings.Trim(digits, "0123456789abcdef") != "" {
		t.Errorf("the salt: %q, %v, want %d lowercase hex digits", salt, err,
			hexDigits)
	}
	hashes, err := os.Stat(filepath.Join(here.hashesDir(), "hashes"))
	if err != nil || hashes.Mode().Perm() != shutFile {
		t.Errorf("the hashes: %v, %v, want %v", hashes.Mode(), err,
			shutFile)
	}
}

// a salt that is there is the salt used: the same list under it makes
// the hashes sweep.Bake would, and the salt is not changed.
func TestAKeptSaltIsUsedAsItStands(t *testing.T) {
	t.Parallel()
	here := setup(t, "zorblax\n")
	write(t, here.salt(), "  a-kept-salt \n")
	if _, err := here.bake(); err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(here.hashes(), "\n")
	if first != "salt a-kept-salt" {
		t.Errorf("the hashes begin %q, want the kept salt", first)
	}
	if kept, _ := os.ReadFile(here.salt()); string(kept) != "  a-kept-salt \n" {
		t.Errorf("the kept salt was rewritten: %q", kept)
	}
}

// each thing that can stop a bake stops it with an error that names the
// place, nothing is said to have been baked, and no word is printed.
func TestBakeRefusesWhatItCannotDo(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == rootUID {
		t.Skip("root writes through a read-only directory")
	}
	cases := map[string]func(t *testing.T, here place) string{
		"an entry too long":             entryTooLong,
		"a salt that cannot be read":    saltUnreadable,
		"hashes that cannot be written": hashesUnwritable,
		"hashes that cannot be removed": hashesUnremovable,
		"nowhere to keep a salt":        nowhereForSalt,
		"a list that cannot be read":    listUnreadable,
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			here := setup(t, "zorblax\n")
			want := set(t, here)
			said, err := here.bake()
			if err == nil || !strings.Contains(err.Error(), want) ||
				said != "" {
				t.Fatalf("said %q, err %v, want an error naming %q",
					said, err, want)
			}
			if strings.Contains(err.Error(), "zorblax") {
				t.Errorf("the error prints a word: %v", err)
			}
		})
	}
}

// entryTooLong puts a four-word never-word in the list. the error names
// its place in the list, and not its words.
func entryTooLong(t *testing.T, here place) string {
	t.Helper()
	write(t, here.words, "one two three four\n")
	return "1"
}

// saltUnreadable puts a directory where the salt is read from.
func saltUnreadable(t *testing.T, here place) string {
	t.Helper()
	mkdir(t, here.salt())
	return "sweep.salt"
}

// hashesUnwritable puts a directory where the hashes are written.
func hashesUnwritable(t *testing.T, here place) string {
	t.Helper()
	mkdir(t, filepath.Join(here.hashesDir(), "hashes"))
	return "hashes"
}

// hashesUnremovable puts a directory with something in it where the
// hashes are taken away from.
func hashesUnremovable(t *testing.T, here place) string {
	t.Helper()
	if err := os.Remove(here.words); err != nil {
		t.Fatal(err)
	}
	mkdir(t, filepath.Join(here.hashesDir(), "hashes", "inside"))
	return "hashes"
}

// shutOut is a directory that cannot be written until the test ends.
type shutOut struct {
	dir  string
	open os.FileMode
}

// reopen opens the directory again.
func (shut shutOut) reopen() {
	_ = os.Chmod(shut.dir, shut.open)
}

// nowhereForSalt leaves the config directory read-only.
func nowhereForSalt(t *testing.T, here place) string {
	t.Helper()
	at := filepath.Dir(here.words)
	readOnly := os.FileMode(0o500)
	if err := os.Chmod(at, readOnly); err != nil {
		t.Fatal(err)
	}
	open := os.FileMode(0o700)
	t.Cleanup(shutOut{dir: at, open: open}.reopen)
	return "sweep.salt"
}

// listUnreadable puts a directory where the never-words list is read
// from.
func listUnreadable(t *testing.T, here place) string {
	t.Helper()
	if err := os.Remove(here.words); err != nil {
		t.Fatal(err)
	}
	mkdir(t, here.words)
	return "sweep.words"
}

// a salt that is there but cannot be read is refused, and left as it
// was: making a fresh one over it would change every hash without a
// word.
func TestASaltItCannotReadIsNeverReplaced(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == rootUID {
		t.Skip("root reads a file its mode refuses")
	}
	here := setup(t, "zorblax\n")
	write(t, here.salt(), "a-salt\n")
	writeOnly := os.FileMode(0o200)
	if err := os.Chmod(here.salt(), writeOnly); err != nil {
		t.Fatal(err)
	}
	_, err := here.bake()
	if err := os.Chmod(here.salt(), shutFile); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(here.salt())
	if err == nil || string(body) != "a-salt\n" {
		t.Errorf("err %v, and the salt is now %q", err, body)
	}
}

// a list that cannot be read refuses the bake and leaves the hashes as
// they were. it does not bake none: that would take the hashes away and
// say the game will build.
func TestAListItCannotReadLeavesTheHashes(t *testing.T) {
	t.Parallel()
	here := setup(t, "zorblax\n")
	if _, err := here.bake(); err != nil {
		t.Fatal(err)
	}
	before := here.hashes()
	listUnreadable(t, here)
	said, err := here.bake()
	if err == nil || said != "" {
		t.Errorf("said %q, err %v, want a refusal", said, err)
	}
	if after := here.hashes(); after != before || after == "" {
		t.Errorf("the hashes changed:\n%q\nto\n%q", before, after)
	}
}

// a comment past the scanner's limit does not cut the list short: the
// words either side of it are both baked.
func TestALongCommentDoesNotCutTheListShort(t *testing.T) {
	t.Parallel()
	scanner := 1 << 16 // defined here: the scanner's default limit
	long := strings.Repeat("c", scanner+scanner)
	here := setup(t, "zorblax\n# "+long+"\nquinta\n")
	said, err := here.bake()
	if err != nil || !strings.Contains(said, "2 never-words") {
		t.Errorf("said %q, err %v, want two words baked", said, err)
	}
}
