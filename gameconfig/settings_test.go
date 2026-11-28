package gameconfig_test

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/gameconfig"
)

func TestProjectSettings(t *testing.T) {
	configHome := t.TempDir()
	path := filepath.Join(configHome, ".config", "game", "config")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`set SLAYER_CACHE /global-cache
set SLAYER_DATA /global-data
project other
  set SLAYER_DATA /other-data
project slayer quiet
  set SLAYER_CACHE ${CACHE}
  set SLAYER_SHELF $SHELF
project slayer
  set SLAYER_CACHE /final-cache
var CACHE /local-cache
var SHELF ${CACHE}/cost$$
hook run :: exit 42
`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := gameconfig.ProjectSettings(configHome, t.TempDir(), "slayer")
	want := map[string]string{
		"SLAYER_CACHE": "/final-cache",
		"SLAYER_DATA":  "/global-data",
		"SLAYER_SHELF": "/local-cache/cost$",
	}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("settings = %v, %v; want %v", got, err, want)
	}
}

func TestProjectSettingsMissingAndInvalid(t *testing.T) {
	configHome := t.TempDir()
	if values, err := gameconfig.ProjectSettings(configHome, "", "slayer"); err != nil || len(values) != 0 {
		t.Fatalf("missing config returned %v, %v", values, err)
	}
	dir := filepath.Join(configHome, ".config", "game")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte("set SLAYER_DATA $UNDEFINED\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if values, err := gameconfig.ProjectSettings(configHome, "", "slayer"); err == nil || len(values) != 0 {
		t.Fatalf("invalid config returned %v, %v", values, err)
	}
}
