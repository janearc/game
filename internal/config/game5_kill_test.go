package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/config"
)

// a folder the walk cannot read is an error, though files before it
// were read.
func TestGame5WalkErrorIsSaid(t *testing.T) {
	repo, home := game5Repo(t, map[string]string{
		".game5/a.game":      "name x\n",
		".game5/lint/b.game": "width 80\n",
	})
	shut(t, filepath.Join(repo, ".game5", "lint"), 0o000)
	var cfg config.Config
	if err := config.FoldGame5(&cfg, repo, home); err == nil {
		t.Error("a folder that cannot be read was not said")
	}
}

// the anti-test: the same repository with the folder open reads.
func TestAntiGame5WalkErrorIsSaid(t *testing.T) {
	repo, home := game5Repo(t, map[string]string{
		".game5/a.game":      "name x\n",
		".game5/lint/b.game": "width 80\n",
	})
	var cfg config.Config
	if err := config.FoldGame5(&cfg, repo, home); err != nil {
		t.Error(err)
	}
}

// a key that may be said more than once, said in two files, is not
// warned about.
func TestGame5ListKeyInTwoFilesIsNotWarned(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/a.game": "omit x\n", ".game5/b.game": "omit y\n",
	})
	if err != nil || len(cfg.Warnings()) != 0 {
		t.Errorf("warned %v: %v", cfg.Warnings(), err)
	}
}

// the anti-test: a key said once, in two files, is.
func TestAntiGame5ListKeyInTwoFilesIsNotWarned(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/a.game": "name x\n", ".game5/b.game": "name y\n",
	})
	if err != nil || len(cfg.Warnings()) != 1 {
		t.Errorf("warned %v: %v", cfg.Warnings(), err)
	}
}

// the first word of a line that begins with a space is empty, and the
// rest has its spaces taken off.
func TestFirstWordOfALineThatBeginsWithASpace(t *testing.T) {
	word, rest := config.FirstWord("\t x y")
	if word != "" || rest != "x y" {
		t.Errorf("cut %q and %q", word, rest)
	}
}

// the anti-test: a line that begins with a word is cut after it.
func TestAntiFirstWordOfALineThatBeginsWithASpace(t *testing.T) {
	word, rest := config.FirstWord("x \t y")
	if word != "x" || rest != "y" {
		t.Errorf("cut %q and %q", word, rest)
	}
	if word, rest = config.FirstWord("x"); word != "x" || rest != "" {
		t.Errorf("cut %q and %q", word, rest)
	}
}

var _ = os.Getpid
