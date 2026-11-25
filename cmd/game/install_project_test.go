package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
)

// moduleWith makes a module named module with a cmd/<name> for each of
// commands, and a built bin/<name> for each of built.
func moduleWith(t *testing.T, module string, commands, built []string) repo.Repo {
	t.Helper()
	root := t.TempDir()
	if module != "" {
		mod := "module " + module + "\n\ngo 1.27\n"
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(mod), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range commands {
		if err := os.MkdirAll(filepath.Join(root, "cmd", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range built {
		if err := os.MkdirAll(filepath.Join(root, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "bin", name), []byte("built "+name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return repo.At(root, nil)
}

func TestInstallInstallsTheModulesCommands(t *testing.T) {
	here := moduleWith(t, "github.com/janearc/barkeep",
		[]string{"barkeep", "lamp"}, []string{"barkeep", "lamp"})
	dir := filepath.Join(t.TempDir(), "bin")
	var out bytes.Buffer
	if err := installCommands(here, dir, &out); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"barkeep", "lamp"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != "built "+name {
			t.Fatalf("%s installed as %q, %v", name, data, err)
		}
		if !strings.Contains(out.String(), filepath.Join(dir, name)) {
			t.Fatalf("install did not say where %s went: %q", name, out.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "game")); !os.IsNotExist(err) {
		t.Fatalf("installing barkeep's commands wrote game: %v", err)
	}
}

func TestInstallNamesAnUnbuiltCommandAndInstallsNone(t *testing.T) {
	here := moduleWith(t, "github.com/janearc/barkeep",
		[]string{"alpha", "beta"}, []string{"alpha"})
	dir := filepath.Join(t.TempDir(), "bin")
	err := installCommands(here, dir, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "bin/beta") ||
		!strings.Contains(err.Error(), "game build") {
		t.Fatalf("unbuilt beta gave %v, want it named with game build", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "alpha")); !os.IsNotExist(err) {
		t.Fatalf("alpha was installed although beta was not built: %v", err)
	}
}

func TestInstallRefusesAModuleWithoutCommands(t *testing.T) {
	here := moduleWith(t, "github.com/janearc/library", nil, nil)
	if err := installCommands(here, t.TempDir(), &bytes.Buffer{}); err == nil {
		t.Fatal("a module with no cmd/ installed something")
	}
}

func TestInstallKnowsWhichModuleItIsIn(t *testing.T) {
	cases := []struct {
		name, module string
		other        bool
	}{
		{"another module installs its own commands", "github.com/janearc/barkeep", true},
		{"game's module installs game", "github.com/janearc/game", false},
		{"outside any module installs game", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			here := moduleWith(t, c.module, nil, nil)
			if got := isOtherModule(here); got != c.other {
				t.Fatalf("isOtherModule = %v, want %v", got, c.other)
			}
		})
	}
}
