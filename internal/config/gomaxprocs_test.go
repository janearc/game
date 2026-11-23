package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// the limits the tests say, defined here: the one the docs show, one
// below it, and one far past any machine.
const (
	limitShown = 2    // defined here: the limit the docs show
	limitBelow = 1    // defined here: the least limit there is
	hugeLimit  = 4096 // defined here: far past any machine's cores
)

// the dotfile's gomaxprocs line is read as the number it says.
func TestGomaxprocsIsRead(t *testing.T) {
	cfg, err := parsed("gomaxprocs 2\n", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Gomaxprocs(); got != limitShown {
		t.Errorf("gomaxprocs is %d, want %d", got, limitShown)
	}
}

// a config that does not say it holds nothing: zero.
func TestAntiGomaxprocsUnsaidIsZero(t *testing.T) {
	cfg, err := parsed("author Ada\n", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Gomaxprocs(); got != count.Nothing {
		t.Errorf("gomaxprocs is %d with no line, want 0", got)
	}
}

// a repository's .game may set it, and it is obeyed: both may be said
// from any game file.
func TestGomaxprocsInAGameFileIsObeyed(t *testing.T) {
	cfg, err := parsed("author Ada\ngomaxprocs 2\n", false)
	if err != nil {
		t.Fatalf("a .game's gomaxprocs line was refused: %v", err)
	}
	if got := cfg.Gomaxprocs(); got != limitShown {
		t.Errorf("a .game's gomaxprocs is %d, want %d", got, limitShown)
	}
}

// the dotfile may say a game line too, and it is obeyed.
func TestGameInTheDotfileIsObeyed(t *testing.T) {
	cfg, err := parsed("author Ada\ngame v0.5.0\n", true)
	if err != nil {
		t.Fatalf("the dotfile's game line was refused: %v", err)
	}
	least, asked := cfg.MinGame()
	if !asked || least.String() != "0.5.0" {
		t.Errorf("the dotfile's game line read as %v, %v", least, asked)
	}
}

// when both files say them, the .game's win, as every .game line does:
// the dotfile is read first and the repository's .game after it.
func TestTheGameFileWinsBothLines(t *testing.T) {
	home, tree := t.TempDir(), t.TempDir()
	dotfile := filepath.Join(home, ".config", "game", "config")
	if err := os.MkdirAll(filepath.Dir(dotfile), 0o700); err != nil {
		t.Fatal(err)
	}
	mine := "author Ada\ngomaxprocs 1\ngame 0.4.0\n"
	if err := os.WriteFile(dotfile, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	theirs := "gomaxprocs 2\ngame 0.5.0\n"
	err := os.WriteFile(filepath.Join(tree, ".game"), []byte(theirs), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home, home, tree)
	if err != nil {
		t.Fatal(err)
	}
	least, _ := cfg.MinGame()
	if cfg.Gomaxprocs() != limitShown || least.String() != "0.5.0" {
		t.Errorf("gomaxprocs %d and game %v, want the .game's 2 and 0.5.0",
			cfg.Gomaxprocs(), least)
	}
}

// a number that is not a whole number of at least one is refused at its
// line.
func TestGomaxprocsNeedsAWholeNumberOfAtLeastOne(t *testing.T) {
	for _, bad := range []string{"0", "-1", "two", "2.5", "+", "1e1"} {
		_, err := parsed("author Ada\ngomaxprocs "+bad+"\n", true)
		want := varsHere + ":2: gomaxprocs: "
		if err == nil || !strings.HasPrefix(err.Error(), want) ||
			!strings.Contains(err.Error(), "whole number of at least 1") {
			t.Errorf("gomaxprocs %s: %v, want it to start %q and say "+
				"a whole number of at least 1", bad, err, want)
		}
	}
}

// a line with no number, or with two words, is refused at its line.
func TestGomaxprocsTakesExactlyOneWord(t *testing.T) {
	for _, bad := range []string{"gomaxprocs\n", "gomaxprocs 1 2\n"} {
		_, err := parsed(bad, true)
		want := varsHere + ":1: gomaxprocs: "
		if err == nil || !strings.HasPrefix(err.Error(), want) ||
			!strings.Contains(err.Error(), "this key takes 1 word") {
			t.Errorf("%q: %v, want it to start %q and say the key "+
				"takes 1 word", bad, err, want)
		}
	}
}

// a second gomaxprocs line is refused at the second line, and the first
// is not what is kept.
func TestASecondGomaxprocsLineIsRefusedByLine(t *testing.T) {
	cfg, err := parsed("gomaxprocs 2\ngomaxprocs 1\n", true)
	want := varsHere + ":2: gomaxprocs: "
	if err == nil || !strings.HasPrefix(err.Error(), want) ||
		!strings.Contains(err.Error(), "this key is on one line at most") {
		t.Fatalf("a second line: %v, want it to start %q and say one "+
			"line at most", err, want)
	}
	if got := cfg.Gomaxprocs(); got == limitBelow {
		t.Errorf("the refused second line was kept: %d", got)
	}
}

// a number far past any machine's is read as it is.
func TestAntiGomaxprocsLargeIsKept(t *testing.T) {
	cfg, err := parsed("gomaxprocs 4096\n", true)
	if err != nil || cfg.Gomaxprocs() != hugeLimit {
		t.Errorf("gomaxprocs 4096: %d, %v", cfg.Gomaxprocs(), err)
	}
}
