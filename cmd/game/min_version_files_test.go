package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// treeWith is a home with a dotfile and a tree with a .game, each saying
// what it is given.
func treeWith(t *testing.T, dot, game string) (string, string) {
	t.Helper()
	whose, tree := t.TempDir(), t.TempDir()
	at := filepath.Join(whose, ".config", "game")
	if err := os.MkdirAll(at, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(at, "config"), []byte(dot), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, ".game"), []byte(game), 0o644); err != nil {
		t.Fatal(err)
	}
	return whose, tree
}

// a game older than the dotfile asks for refuses, and names the dotfile;
// when the .game asks too, its line stands and the refusal names the .game.
func TestNeedGameNamesTheFileThatAsked(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ dot, game, by string }{
		{"game 0.6.0", "name x", "your game config asks for game 0.6.0"},
		{"game 0.6.0", "game 0.5.0", ".game asks for game 0.5.0"},
		{"game 0.5.0", "game 0.6.0", ".game asks for game 0.6.0"},
	} {
		cfg := loadedAs(t, "", []string{row.dot}, []string{row.game})
		err := needGame(cfg, "0.4.6", &bytes.Buffer{})
		if err == nil || !strings.HasPrefix(err.Error(), row.by) ||
			!strings.Contains(err.Error(), installLine) {
			t.Errorf("%+v: refused %v", row, err)
		}
	}
}

// a game that cannot tell its version, as one built from the road, runs
// and says nothing
func TestNeedGameCannotTellRunsAndSaysNothing(t *testing.T) {
	t.Parallel()
	cfg := loadedAs(t, "", []string{"game 0.6.0"}, []string{"name x"})
	var said bytes.Buffer
	if err := needGame(cfg, "", &said); err != nil || said.Len() != 0 {
		t.Errorf("said %q, err %v", said.String(), err)
	}
}

// a file this game cannot parse, which asks for a newer game, is refused
// for the game and not for its first unknown key. a file that asks for no
// newer game keeps its parse error.
func TestOlderGameSaysSoBeforeAnUnknownKey(t *testing.T) {
	t.Parallel()
	parse := errors.New("f:1: bogus: not a key")
	for _, row := range []struct{ dot, game, want string }{
		{"game 0.6.0\nbogus 1\n", "name x\n", "your game config asks for game 0.6.0"},
		{"name x\n", "bogus 1\ngame 0.6.0\n", ".game asks for game 0.6.0"},
		{"game 0.6.0\nbogus 1\n", "game 0.7.0\n", ".game asks for game 0.7.0"},
		{"game 0.7.0\nbogus 1\n", "game 0.6.0\n", ".game asks for game 0.6.0"},
		{"game 0.6.0\nbogus 1\n", "game 0.6.0\n", ".game asks for game 0.6.0"},
		// the .game's line stands and this game meets it
		{"game 0.7.0\nbogus 1\n", "game 0.4.0\n", "not a key"},
		{"bogus 1\n", "name x\n", "not a key"},
		{"game 0.4.0\nbogus 1\n", "name x\n", "not a key"},
	} {
		whose, tree := treeWith(t, row.dot, row.game)
		err := olderThanAsked(parse, whose, tree, "0.5.0")
		if err == nil {
			t.Fatalf("%+v: no error at all", row)
		}
		if !strings.Contains(err.Error(), row.want) {
			t.Errorf("%+v: got %v", row, err)
		}
		if strings.Contains(row.want, "asks") && strings.Contains(err.Error(), "not a key") {
			t.Errorf("%+v: named the unknown key: %v", row, err)
		}
	}
	whose, tree := treeWith(t, "game 0.6.0\n", "name x\n")
	if err := olderThanAsked(parse, whose, tree, ""); err != parse {
		t.Errorf("a game that cannot tell its version changed the error: %v", err)
	}
}
