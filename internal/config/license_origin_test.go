package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

func TestLicenseOriginFollowsTheWinningConfiguration(t *testing.T) {
	var cfg config.Config
	if err := cfg.Parse(strings.NewReader("license /personal/license\n"),
		"config", "/home", true); err != nil {
		t.Fatal(err)
	}
	if cfg.ProjectLicense() || cfg.License() != "/personal/license" {
		t.Fatalf("personal license marked as project: %q", cfg.License())
	}
	if err := cfg.Parse(strings.NewReader("license docs/license\n"),
		".game", "/home", false); err != nil {
		t.Fatal(err)
	}
	if !cfg.ProjectLicense() || cfg.License() != "docs/license" {
		t.Fatalf("project license lost provenance: %q", cfg.License())
	}
	if err := cfg.Parse(strings.NewReader("license /another/personal\n"),
		"config", "/home", true); err != nil {
		t.Fatal(err)
	}
	if cfg.ProjectLicense() || cfg.License() != "/another/personal" {
		t.Fatalf("personal override marked as project: %q", cfg.License())
	}
}

func TestLoadLicenseOriginAcrossGameFiles(t *testing.T) {
	for _, tt := range []struct {
		name, game, game5, want string
		project                 bool
	}{
		{"personal fallback", "name x\n", "lint width 80\n",
			"/personal/license", false},
		{"game wins", "name x\nlicense game-license\n", "lint width 80\n",
			"game-license", true},
		{"game5 wins", "name x\nlicense game-license\n",
			"license game5-license\n", "game5-license", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home, tree := t.TempDir(), t.TempDir()
			configDir := filepath.Join(home, ".config", "game")
			if err := os.MkdirAll(configDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(configDir, "config"),
				[]byte("license /personal/license\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(tree, ".game"),
				[]byte(tt.game), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(tree, ".game5"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(tree, ".game5", "project.game"),
				[]byte(tt.game5), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(home, home, tree)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.License() != tt.want || cfg.ProjectLicense() != tt.project {
				t.Fatalf("license %q project %v", cfg.License(), cfg.ProjectLicense())
			}
		})
	}
}

func TestDifferencesIncludesLicenseOrigin(t *testing.T) {
	personal, err := parsed("license same.txt\n", true)
	if err != nil {
		t.Fatal(err)
	}
	project, err := parsed("license same.txt\n", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"licenseFromProject: false, then true"}
	if got := config.Differences(personal, project); !slices.Equal(got, want) {
		t.Fatalf("differences = %v, want %v", got, want)
	}
	if got := config.Differences(project, project); len(got) != 0 {
		t.Fatalf("identical project settings differ: %v", got)
	}
}
