package seal_test

import (
	"strings"
	"testing"

	"github.com/janearc/game/internal/seal"
)

// a sealed file ends in the seal as a comment, and checks as sealed and
// unchanged.
func TestSealIsTheLastLineAndChecksUnchanged(t *testing.T) {
	sealed := seal.Seal("name game\nrapid checks 10\n", "")
	if !strings.HasPrefix(sealed, "name game\nrapid checks 10\n# seal sha256:") ||
		strings.Count(sealed, "\n") != 3 || !strings.HasSuffix(sealed, "\n") {
		t.Fatalf("sealed:\n%s", sealed)
	}
	if got := seal.Check(sealed); got != seal.Unchanged {
		t.Fatalf("checks %v", got)
	}
	if seal.Body(sealed) != "name game\nrapid checks 10\n" {
		t.Fatalf("body %q", seal.Body(sealed))
	}
}

// an agent's seal is the hash with its session, on the same line.
func TestSealCarriesASession(t *testing.T) {
	sealed := seal.Seal("a 1\n", "abc123")
	if !strings.HasSuffix(sealed, " session:abc123\n") ||
		seal.Check(sealed) != seal.Unchanged {
		t.Fatalf("sealed:\n%s", sealed)
	}
}

// the anti-tests: a byte changed above the seal, a seal line changed, or
// a seal for other text is changed since it was sealed.
func TestAntiAChangedFileIsChanged(t *testing.T) {
	sealed := seal.Seal("a 1\nb 2\n", "")
	for name, text := range map[string]string{
		"a changed byte": strings.Replace(sealed, "b 2", "b 3", 1),
		"a line added":   "c 3\n" + sealed,
		"a line removed": strings.Replace(sealed, "a 1\n", "", 1),
		"a changed hash": strings.Replace(sealed, "sha256:", "sha256:0", 1),
		"another's seal": "x\n" + seal.Seal("y\n", ""),
	} {
		if got := seal.Check(text); got != seal.Changed {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// the anti-test: no seal line, a truncated file and an empty one are not
// sealed.
func TestAntiNoSealIsNotSealed(t *testing.T) {
	sealed := seal.Seal("a 1\n", "")
	for name, text := range map[string]string{
		"none": "a 1\n", "empty": "", "truncated": sealed[:len(sealed)-80],
		"a comment": "a 1\n# seal me\n", "seal not last": sealed + "b 2\n",
	} {
		if got := seal.Check(text); got != seal.NotSealed {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// sealing again seals what is above the old seal, and a body with no
// newline gets one.
func TestSealAgainReplacesTheOldSeal(t *testing.T) {
	once := seal.Seal("a 1", "")
	twice := seal.Seal(once, "")
	if once != twice || strings.Count(twice, "# seal") != 1 {
		t.Fatalf("once %q, twice %q", once, twice)
	}
	if seal.Body("no seal\n") != "no seal\n" || seal.Body("") != "" {
		t.Fatal("body of an unsealed file is the file")
	}
	if seal.Check(seal.Seal("", "")) != seal.Unchanged {
		t.Fatal("an empty body does not seal")
	}
}

// the three answers are said in pzm's words.
func TestStatesAreSaidInPzmsWords(t *testing.T) {
	for state, want := range map[seal.State]string{
		seal.Unchanged: "sealed and unchanged",
		seal.Changed:   "changed since it was sealed",
		seal.NotSealed: "not sealed",
	} {
		if state.String() != want {
			t.Errorf("%d says %q", state, state.String())
		}
	}
}
