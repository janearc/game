package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// version is a version, said as the tests need it.
func version(t *testing.T, text string) config.Version {
	t.Helper()
	got, ok := config.ParseVersion(text)
	if !ok {
		t.Fatalf("%q is not a version", text)
	}
	return got
}

// TestVersionsAreReadFromTestdata: testdata/versions.txt says which texts
// are a version and which are not.
func TestVersionsAreReadFromTestdata(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("testdata/versions.txt")
	if err != nil {
		t.Fatal(err)
	}
	seen := count.Nothing
	for _, each := range strings.Split(string(body), "\n") {
		if each == "" || strings.HasPrefix(each, "#") {
			continue
		}
		kind, text, _ := strings.Cut(each, " ")
		_, ok := config.ParseVersion(text)
		seen++
		if ok != (kind == "good") {
			t.Errorf("%q: parsed %v, the file says %s", text, ok, kind)
		}
	}
	if !count.Positive(seen) {
		t.Error("the file held no versions")
	}
}

// TestVersionsAreOrdered: major beats minor beats patch, and a version
// is not before itself.
func TestVersionsAreOrdered(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("testdata/version_order.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, each := range strings.Split(string(body), "\n") {
		if each == "" || strings.HasPrefix(each, "#") {
			continue
		}
		older, newer, _ := strings.Cut(each, " ")
		low, high := version(t, older), version(t, newer)
		if !low.Before(high) || high.Before(low) || low.Before(low) {
			t.Errorf("%s should be before %s, and only that way", older,
				newer)
		}
	}
}

// TestVersionIsSaidWithoutAV: a version prints as MAJOR.MINOR.PATCH
// whether it was read with a v or not.
func TestVersionIsSaidWithoutAV(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"0.5.0", "v0.5.0"} {
		if got := version(t, text).String(); got != "0.5.0" {
			t.Errorf("%q said %q", text, got)
		}
	}
}

// TestGameLineIsRead: a .game says the least game it needs; with no such
// line, none is asked for.
func TestGameLineIsRead(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"game 0.5.0\n", "game v0.5.0\n"} {
		cfg, err := parsed(src, false)
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		least, asked := cfg.MinGame()
		if !asked || least.String() != "0.5.0" {
			t.Errorf("%q: asked %v for %v", src, asked, least)
		}
	}
	cfg, err := parsed("name x\n", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, asked := cfg.MinGame(); asked {
		t.Error("a .game with no game line asked for a version")
	}
}

// TestGameLineIsRefusedByLine: a version that is not MAJOR.MINOR.PATCH,
// or a second game line, is refused with the file and its line number.
func TestGameLineIsRefusedByLine(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"name x\ngame soon\n":        "the.file:2: game: ",
		"game 0.4\n":                 "the.file:1: game: ",
		"game 1.2.3.4\n":             "the.file:1: game: ",
		"game 0.5.0\n\ngame 0.6.0\n": "the.file:3: game: ",
	} {
		_, err := parsed(src, false)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
}

// TestGameLineIsTheDotfilesToo: the person's own config may say which
// game it needs, once, and the refusal by line holds there as well.
func TestGameLineIsTheDotfilesToo(t *testing.T) {
	t.Parallel()
	cfg, err := parsed("game 0.5.0\n", true)
	if err != nil {
		t.Fatalf("the dotfile refused a game line: %v", err)
	}
	least, asked := cfg.MinGame()
	if !asked || least.String() != "0.5.0" ||
		cfg.AskedBy() != "your game config" {
		t.Errorf("asked %v for %v by %q", asked, least, cfg.AskedBy())
	}
	_, err = parsed("game 0.5.0\ngame 0.6.0\n", true)
	if err == nil || !strings.Contains(err.Error(), "the.file:2: game: ") {
		t.Errorf("a second dotfile game line stood: %v", err)
	}
}

// writeAt writes a file and the folders above it.
func writeAt(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestTheGameFilesLineWinsAndNamesItsFile: of the dotfile's game line and
// the .game's, the .game's stands, and the config says which file asked.
func TestTheGameFilesLineWinsAndNamesItsFile(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ dot, repo, want, by string }{
		{"game 0.6.0\n", "game 0.5.0\n", "0.5.0", ".game"},
		{"game 0.5.0\n", "game 0.6.0\n", "0.6.0", ".game"},
		{"game 0.5.0\n", "name x\n", "0.5.0", "your game config"},
		{"game 0.5.0\n", "game 0.5.0\n", "0.5.0", ".game"},
		{"exclude a/\n", "game 0.5.0\n", "0.5.0", ".game"},
	} {
		home, tree := t.TempDir(), t.TempDir()
		writeAt(t, filepath.Join(home, ".config", "game", "config"), row.dot)
		writeAt(t, filepath.Join(tree, ".game"), row.repo)
		cfg, err := config.Load(home, home, tree)
		if err != nil {
			t.Fatalf("%+v: %v", row, err)
		}
		least, _ := cfg.MinGame()
		if least.String() != row.want || cfg.AskedBy() != row.by {
			t.Errorf("%+v: got %v by %q", row, least, cfg.AskedBy())
		}
	}
}

// TestGameAskedIsReadPastAnUnknownKey: the game line is found in a file
// this game cannot parse, and only a top-level line counts.
func TestGameAskedIsReadPastAnUnknownKey(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := filepath.Join(dir, "f")
	for src, want := range map[string]string{
		"gomaxprocs 2\ngame 0.9.0\n": "0.9.0",
		"# game 0.9.0\nname x\n":     "",
		"project a\n\tgame 0.9.0\n":  "",
		"game soon\n":                "",
		"gamex 1.2.3\n":              "",
		"game\t0.9.0\n":              "0.9.0",
		"game 0.6.0 # note\n":        "", // the parser refuses a trailing comment
	} {
		writeAt(t, at, src)
		got, ok := config.GameAsked(at)
		if (want == "") == ok || (ok && got.String() != want) {
			t.Errorf("%q: got %v %v, want %q", src, got, ok, want)
		}
	}
	if _, ok := config.GameAsked(filepath.Join(dir, "none")); ok {
		t.Error("a missing file asked for a game")
	}
}
