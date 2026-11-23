package config_test

import (
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

// varsHere is the file name parsed uses in its refusals.
const varsHere = "the.file"

// a var is used as $NAME and as ${NAME}, and both read the same value.
func TestVarsExpandInBothForms(t *testing.T) {
	src := "var BASE /mnt/homes\n" +
		"set ONE $BASE/one\n" +
		"set TWO ${BASE}/two\n" +
		"set TAIL ${BASE}x\n"
	cfg, err := parsed(src, true)
	if err != nil {
		t.Fatal(err)
	}
	set := cfg.Set()
	if set["ONE"] != "/mnt/homes/one" || set["TWO"] != "/mnt/homes/two" ||
		set["TAIL"] != "/mnt/homesx" {
		t.Errorf("the values read as %v", set)
	}
}

// a var may use another that the file defines after it: the vars are read
// first.
func TestAVarMayUseALaterVar(t *testing.T) {
	cfg, err := parsed("var A $B/a\nvar B /b\nset K $A\n", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Set()["K"]; got != "/b/a" {
		t.Errorf("K read as %q, want /b/a", got)
	}
}

// author, name, license and words are reached by their keys, with the
// value the file gave them.
func TestKeySettingsAreVars(t *testing.T) {
	src := "author Ada\nlicense $author.txt\nset WHO by-$author\n"
	cfg, err := parsed(src, true)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.License() != "Ada.txt" || cfg.Set()["WHO"] != "by-Ada" {
		t.Errorf("license %q, WHO %q", cfg.License(), cfg.Set()["WHO"])
	}
	game, err := parsed("name thing\nlicense $name.txt\n", false)
	if err != nil {
		t.Fatal(err)
	}
	if game.License() != "thing.txt" {
		t.Errorf("license %q, want thing.txt", game.License())
	}
}

// a words line is a key setting like the others, as it was given.
func TestWordsIsAVar(t *testing.T) {
	cfg, err := parsed("words ~/w.txt\nlicense $words\n", true)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.License() != "/h/w.txt" {
		t.Errorf("license %q, want /h/w.txt", cfg.License())
	}
}

// two dollars are one dollar, and it starts no name.
func TestTwoDollarsAreOne(t *testing.T) {
	cfg, err := parsed("var A x\nset K a$$A$$\n", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Set()["K"]; got != "a$A$" {
		t.Errorf("K read as %q, want a$A$", got)
	}
}

// a name nothing defines is refused at its line, and the refusal names
// the vars the file has.
func TestAnUnknownVarIsRefusedByLine(t *testing.T) {
	_, err := parsed("author Ada\nvar A 1\nset K $NOPE\n", true)
	if err == nil {
		t.Fatal("a var nothing defines was read")
	}
	want := varsHere + ":3: set: NOPE is no var: the vars here are A, author"
	if err.Error() != want {
		t.Errorf("refused as\n%s\nwant\n%s", err, want)
	}
}

// with no var at all the refusal still says so.
func TestAnUnknownVarWithNoneDefined(t *testing.T) {
	_, err := parsed("set K ${NOPE}\n", true)
	if err == nil || !strings.Contains(err.Error(),
		"NOPE is no var: the vars here are none") {
		t.Errorf("refused as %v", err)
	}
}

// a var defined twice is refused at the second line.
func TestAVarDefinedTwiceIsRefusedByLine(t *testing.T) {
	_, err := parsed("var A 1\nset K 2\nvar A 3\n", true)
	if err == nil {
		t.Fatal("a var defined twice was read")
	}
	want := varsHere + ":3: var: A is defined twice, first at line 1"
	if err.Error() != want {
		t.Errorf("refused as\n%s\nwant\n%s", err, want)
	}
}

// a var named like a key setting would hide it, and a name starts with a
// letter.
func TestAVarNameIsRefusedWhenItCannotBeOne(t *testing.T) {
	for _, name := range []string{"author", "1st", "a-b", "a.b"} {
		_, err := parsed("var "+name+" x\n", true)
		if err == nil {
			t.Errorf("var %s was read", name)
			continue
		}
		if !strings.HasPrefix(err.Error(), varsHere+":1: var: ") {
			t.Errorf("var %s refused as %v", name, err)
		}
	}
}

// a var that uses itself, directly or through another, is refused where
// it says so.
func TestAVarThatUsesItselfIsRefused(t *testing.T) {
	_, err := parsed("var A $B\nvar B $A\n", true)
	if err == nil || !strings.Contains(err.Error(), "refers to itself") {
		t.Errorf("a loop of vars was read: %v", err)
	}
}

// a dollar that a letter or a brace does not follow is refused by line,
// on purpose, and the refusal says to write two for a dollar.
func TestALoneDollarIsRefused(t *testing.T) {
	for _, text := range []string{"$", "$1", "a $ b", `_mock\.go$`} {
		_, err := parsed("var A x\nset K "+text+"\n", true)
		if err == nil || !strings.Contains(err.Error(), varsHere+":2: set: ") {
			t.Errorf("%q was read: %v", text, err)
			continue
		}
		if !strings.Contains(err.Error(), "write $$ for a dollar") {
			t.Errorf("%q refused as %v, which does not name $$", text, err)
		}
	}
}

// a brace that is never closed says so, and not that a name is wanted.
func TestABraceNeverClosedSaysSo(t *testing.T) {
	_, err := parsed("var A x\nset K ${A\n", true)
	want := varsHere + ":2: set: ${A has no closing brace"
	if err == nil || err.Error() != want {
		t.Errorf("refused as %v, want %s", err, want)
	}
}

// a dollar and a brace start a name, and a brace with no name is refused.
func TestABraceAfterADollarWantsAName(t *testing.T) {
	for _, text := range []string{"${}", "${1}"} {
		_, err := parsed("var A x\nset K "+text+"\n", true)
		if err == nil || !strings.Contains(err.Error(), varsHere+":2: set: ") {
			t.Errorf("%q was read: %v", text, err)
		}
	}
}

// the vars of the dotfile do not reach the .game, and the .game's do not
// reach the dotfile.
func TestVarsDoNotCrossFiles(t *testing.T) {
	var cfg config.Config
	read := strings.NewReader("var A /a\n")
	if err := cfg.Parse(read, "dot", "/h", true); err != nil {
		t.Fatal(err)
	}
	err := cfg.Parse(strings.NewReader("license $A\n"), "game", "/h", false)
	if err == nil || !strings.Contains(err.Error(), "game:1: license: A is no var") {
		t.Errorf("the .game used the dotfile's var: %v", err)
	}
	var other config.Config
	read = strings.NewReader("var B /b\n")
	if err := other.Parse(read, "game", "/h", false); err != nil {
		t.Fatal(err)
	}
	err = other.Parse(strings.NewReader("set K $B\n"), "dot", "/h", true)
	if err == nil || !strings.Contains(err.Error(), "dot:1: set: B is no var") {
		t.Errorf("the dotfile used the .game's var: %v", err)
	}
}

// the refusal of a var in its own line is not said again where it is
// used.
func TestARefusedVarIsTold(t *testing.T) {
	_, err := parsed("var A $NOPE\nset K $A\n", true)
	if err == nil {
		t.Fatal("a refused var was used")
	}
	text := err.Error()
	if !strings.Contains(text, varsHere+":1: var: NOPE is no var") ||
		!strings.Contains(text, varsHere+":2: set: A is refused at line 1") {
		t.Errorf("refused as\n%s", text)
	}
}
