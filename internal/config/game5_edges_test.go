package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// a warning names its file, and its line when it has one.
func TestGame5WarningSaysWhere(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/a.game": "name x\ngame 0.5.0\n",
	})
	if err != nil || len(cfg.Warnings()) != count.One {
		t.Fatalf("warned %v: %v", cfg.Warnings(), err)
	}
	said := cfg.Warnings()[count.First].String()
	want := filepath.Join(".game5", "a.game") + ":2: game is not said"
	if !strings.Contains(said, want) {
		t.Fatalf("%q does not hold %q", said, want)
	}
}

// the anti-test: a warning about a whole file has no line number.
func TestAntiGame5WarningSaysWhere(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{".game5/a.game": "\n"})
	if err != nil || len(cfg.Warnings()) != count.One {
		t.Fatalf("warned %v: %v", cfg.Warnings(), err)
	}
	said := cfg.Warnings()[count.First].String()
	want := filepath.Join(".game5", "a.game") + ": the file is empty"
	if !strings.Contains(said, want) {
		t.Fatalf("%q does not hold %q", said, want)
	}
}

// shut makes a path unreadable for the test, and readable again after it.
func shut(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o755) })
}

// edges are the repositories a .game5 cannot be read from, each made by
// its shut, which may be nil for a repository that is not there at all.
var edges = map[string]struct {
	files map[string]string
	shut  func(t *testing.T, repo string)
}{
	"repository is a file": {nil, func(t *testing.T, repo string) {
		writeAt(t, filepath.Join(repo, "file"), "x\n")
	}},
	"repository not searchable": {
		map[string]string{".game5/a.game": "name x\n"},
		func(t *testing.T, repo string) { shut(t, repo, 0o600) },
	},
	"folder not readable": {
		map[string]string{".game5/lint/a.game": "width 80\n"},
		func(t *testing.T, repo string) {
			shut(t, filepath.Join(repo, ".game5", "lint"), 0o000)
		},
	},
	"file not readable": {
		map[string]string{".game5/lint/a.game": "width 80\n"},
		func(t *testing.T, repo string) {
			shut(t, filepath.Join(repo, ".game5", "lint",
				"a.game"), 0o000)
		},
	},
}

// a .game5 that cannot be read is an error, never read as nothing.
func TestGame5UnreadableIsAnError(t *testing.T) {
	t.Parallel()
	for name, edge := range edges {
		repo, home := game5Repo(t, edge.files)
		edge.shut(t, repo)
		at := repo
		if edge.files == nil {
			at = filepath.Join(repo, "file")
		}
		var cfg config.Config
		if err := config.FoldGame5(&cfg, at, home); err == nil {
			t.Errorf("%s: read as nothing", name)
		}
	}
}

// the anti-test: the same repositories, readable, or not there at all,
// are no error.
func TestAntiGame5UnreadableIsAnError(t *testing.T) {
	t.Parallel()
	for name, edge := range edges {
		repo, home := game5Repo(t, edge.files)
		at := repo
		if edge.files == nil {
			at = filepath.Join(repo, "absent")
		}
		var cfg config.Config
		if err := config.FoldGame5(&cfg, at, home); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// an empty .game5 says nothing and reads nothing.
func TestGame5EmptyDirectory(t *testing.T) {
	t.Parallel()
	repo, home := game5Repo(t, nil)
	if err := os.Mkdir(filepath.Join(repo, ".game5"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home, home, repo)
	if err != nil || cfg.Warnings() != nil {
		t.Fatalf("warned %v: %v", cfg.Warnings(), err)
	}
}

// the anti-test: a .game5 with an empty file in it says so.
func TestAntiGame5EmptyDirectory(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{".game5/a.game": ""})
	if err != nil || len(cfg.Warnings()) != count.One {
		t.Fatalf("warned %v: %v", cfg.Warnings(), err)
	}
}
