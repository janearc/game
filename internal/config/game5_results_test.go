package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// kept is a repository with a .game and a .game5 that holds only what
// game keeps there itself, as after a check has filed its results.
func kept(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	writeAt(t, filepath.Join(repo, ".game"), "name x\n")
	writeAt(t, filepath.Join(repo, config.Game5, "testing", "results",
		"x", "ab.json"), "{}\n")
	writeAt(t, filepath.Join(repo, config.Game5, "metrics",
		"analysis.md"), "# x\n")
	return repo
}

// TestGame5OfResultsOnlyIsNotWarnedAbout: a .game repository whose
// .game5 holds only testing and metrics says its settings once, in
// .game, so nothing is warned about and convert may still write.
func TestGame5OfResultsOnlyIsNotWarnedAbout(t *testing.T) {
	t.Parallel()
	repo := kept(t)
	cfg, err := config.Load(t.TempDir(), t.TempDir(), repo)
	if err != nil || count.Positive(len(cfg.Warnings())) {
		t.Fatalf("warned %v, err %v", cfg.Warnings(), err)
	}
	done, err := config.Convert(repo)
	if err != nil {
		t.Fatalf("convert refused a .game5 of results only: %v", err)
	}
	if err := done.Write(repo); err != nil {
		t.Fatalf("convert did not write beside the results: %v", err)
	}
	if differs := done.Verify(repo); count.Positive(len(differs)) {
		t.Errorf("differs: %v", differs)
	}
}

// the anti-test: one settings file beside the results, and the .game is
// warned about and convert writes nothing.
func TestGame5OfResultsAndASettingIsWarnedAbout(t *testing.T) {
	t.Parallel()
	repo := kept(t)
	writeAt(t, filepath.Join(repo, config.Game5, "project.game"),
		"license MIT\n")
	cfg, err := config.Load(t.TempDir(), t.TempDir(), repo)
	if err != nil || len(cfg.Warnings()) != count.One {
		t.Fatalf("warned %v, err %v", cfg.Warnings(), err)
	}
	_, err = config.Convert(repo)
	if !errors.Is(err, config.ErrConverted) {
		t.Errorf("convert wrote over a .game5 with settings: %v", err)
	}
}

// TestGame5ThatIsAFileIsNotWrittenOver: a .game5 that is a file is
// something a person put there, so convert writes nothing.
func TestGame5ThatIsAFileIsNotWrittenOver(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	writeAt(t, filepath.Join(repo, ".game"), "name x\n")
	writeAt(t, filepath.Join(repo, config.Game5), "mine\n")
	if _, err := config.Convert(repo); !errors.Is(err,
		config.ErrConverted) {
		t.Errorf("convert wrote over a file named .game5: %v", err)
	}
}

// TestGame5ThatCannotBeReadIsNotWrittenOver: a .game5 that cannot be
// listed may hold anything, so it says settings and convert writes
// nothing.
func TestGame5ThatCannotBeReadIsNotWrittenOver(t *testing.T) {
	t.Parallel()
	repo := kept(t)
	closed := filepath.Join(repo, config.Game5)
	if err := os.Chmod(closed, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	if _, err := config.Convert(repo); !errors.Is(err,
		config.ErrConverted) {
		t.Errorf("convert went on past a .game5 it could not read: %v",
			err)
	}
}

// TestConvertWritesOverNoFile: a file that appears where convert is
// about to write, after it has looked, is left as it is.
func TestConvertWritesOverNoFile(t *testing.T) {
	t.Parallel()
	repo := kept(t)
	done, err := config.Convert(repo)
	if err != nil || count.None(len(done.Files)) {
		t.Fatalf("convert: %v, %d files", err, len(done.Files))
	}
	theirs := filepath.Join(repo, done.Files[count.First].Path)
	writeAt(t, filepath.Join(repo, config.Game5, "testing", "x"), "")
	if err := os.MkdirAll(filepath.Dir(theirs), 0o755); err != nil {
		t.Fatal(err)
	}
	// planted under testing's cover: the folder still says no settings
	// when Write looks, so only the create can refuse.
	if err := os.WriteFile(theirs, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = done.Write(repo)
	kept, _ := os.ReadFile(theirs)
	if !errors.Is(err, config.ErrConverted) || string(kept) != "mine\n" {
		t.Errorf("wrote over a file: %v, now %q", err, kept)
	}
}

// the anti-test of the two above: a .game5 that can be read and cannot
// be written to fails as itself, and is not called converted.
func TestConvertSaysWhenItCannotWrite(t *testing.T) {
	t.Parallel()
	repo := kept(t)
	done, err := config.Convert(repo)
	if err != nil {
		t.Fatal(err)
	}
	closed := filepath.Join(repo, config.Game5)
	if err := os.Chmod(closed, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	err = done.Write(repo)
	if err == nil || errors.Is(err, config.ErrConverted) {
		t.Errorf("a write that could not be made: %v", err)
	}
}
