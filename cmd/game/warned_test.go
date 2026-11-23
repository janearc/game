package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

// warnedOn is what sayWarnings says for a repository holding the one file
// given, by its slash path.
func warnedOn(t *testing.T, name, text string) string {
	t.Helper()
	home, repo := t.TempDir(), t.TempDir()
	at := filepath.Join(repo, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home, home, repo)
	if err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	sayWarnings(cfg, &errs)
	return errs.String()
}

// a .game5 warning is said once, on its own line, with its file and line.
func TestWarningsAreSaidOnce(t *testing.T) {
	t.Parallel()
	said := warnedOn(t, ".game5/a.game", "name x\ngame 0.5.0\n")
	want := filepath.Join(".game5", "a.game") + ":2: game is not said"
	if strings.Count(said, "game: warning: ") != 1 ||
		!strings.Contains(said, want) || !strings.HasSuffix(said, "\n") {
		t.Fatalf("said %q, want one line holding %q", said, want)
	}
}

// the anti-test: the same line in .game is read, and nothing is said.
func TestAntiWarningsAreSaidOnce(t *testing.T) {
	t.Parallel()
	if said := warnedOn(t, ".game", "name x\ngame 0.5.0\n"); said != "" {
		t.Fatalf("said %q for a .game", said)
	}
}
