package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

func TestQuietAppliesOnlyToTheNamedProject(t *testing.T) {
	home, tree := t.TempDir(), t.TempDir()
	dir := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	settings := "project one quiet\n    road /one\nproject two\n    road /two\n"
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		name  string
		quiet bool
	}{{"one", true}, {"two", false}, {"other", false}} {
		if err := os.WriteFile(filepath.Join(tree, ".game"), []byte("name "+item.name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(home, home, tree)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{".game", ".mutants"} {
			if slices.Contains(cfg.Omit(), path) != item.quiet ||
				slices.Contains(cfg.ExcludeExact(), path) != item.quiet {
				t.Errorf("%s: omit %v, exact excludes %v", item.name, cfg.Omit(), cfg.ExcludeExact())
			}
		}
		if len(cfg.Exclude()) != 0 {
			t.Errorf("quiet changed prefix exclusions: %v", cfg.Exclude())
		}
	}
}

func TestQuietRejectsUnknownProjectOption(t *testing.T) {
	var cfg config.Config
	err := cfg.Parse(strings.NewReader("project x quietly\n    road /x\n"), "config", "/home", true)
	if err == nil || !strings.Contains(err.Error(), "only option is quiet") {
		t.Fatalf("unknown project option: %v", err)
	}
}

func TestQuietUsesAProjectNameFromGame5(t *testing.T) {
	home, tree := t.TempDir(), t.TempDir()
	dir := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	settings := "project one quiet\n    road /one\n" +
		"project one\n    dist /one-dist\n"
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	game5 := filepath.Join(tree, ".game5")
	if err := os.Mkdir(game5, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(game5, "project.game"),
		[]byte("name one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home, home, tree)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cfg.Omit(), ".game") ||
		!slices.Contains(cfg.ExcludeExact(), ".mutants") {
		t.Fatalf("quiet was lost for .game5 or a repeated block: %v, %v",
			cfg.Omit(), cfg.ExcludeExact())
	}
}
