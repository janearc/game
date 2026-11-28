package config_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// a mutant's outcome filed in the results is under testing, which is
// never read: a repository with a .game and such a file draws no
// warning, and the .gitignore the store writes beside it draws none.
func TestAMutantOutcomeInGame5DrawsNoWarning(t *testing.T) {
	t.Parallel()
	repo := kept(t)
	folder := filepath.Join(repo, config.Game5, "testing", "results", "x",
		"ab.mutants")
	writeAt(t, filepath.Join(folder, "cd.json"), "{}\n")
	writeAt(t, filepath.Join(repo, config.Game5, "testing", "results",
		".gitignore"), "*\n")
	cfg, err := config.Load(t.TempDir(), t.TempDir(), repo)
	if err != nil || count.Positive(len(cfg.Warnings())) {
		t.Errorf("warned %v, err %v", cfg.Warnings(), err)
	}
}

// the anti-test: a file in .game5 that is not a setting and not under
// testing is still warned about, beside the outcomes.
func TestAStrayFileBesideTheOutcomesIsStillWarnedAbout(t *testing.T) {
	t.Parallel()
	repo := kept(t)
	writeAt(t, filepath.Join(repo, config.Game5, "testing", "results", "x",
		"ab.mutants", "cd.json"), "{}\n")
	writeAt(t, filepath.Join(repo, config.Game5, "stray.txt"), "x\n")
	cfg, err := config.Load(t.TempDir(), t.TempDir(), repo)
	named := false
	for _, warning := range cfg.Warnings() {
		named = named || strings.Contains(fmt.Sprint(warning), "stray.txt")
	}
	if err != nil || !named {
		t.Errorf("the stray file was not warned of: %v, err %v",
			cfg.Warnings(), err)
	}
}
