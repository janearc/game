package lint_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lint"
)

func TestLintAndHardenConfineSourceReads(t *testing.T) {
	for _, mode := range []string{"final", "directory"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			outside := t.TempDir()
			if err := os.WriteFile(filepath.Join(outside, "secret.md"),
				[]byte("secret!\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(outside, "secret.go"),
				[]byte("package secret\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			md, gofile := "secret.md", "secret.go"
			if mode == "directory" {
				if err := os.Symlink(outside,
					filepath.Join(root, "linked")); err != nil {
					t.Fatal(err)
				}
				md, gofile = "linked/secret.md", "linked/secret.go"
			} else {
				for _, name := range []string{md, gofile} {
					if err := os.Symlink(filepath.Join(outside, name),
						filepath.Join(root, name)); err != nil {
						t.Fatal(err)
					}
				}
			}
			findings, err := described(t, config.Ruled("exclaim")).
				Run(tracking(t, root, md))
			if err == nil || len(findings) != 0 {
				t.Fatalf("lint read outside file: findings %v, error %v", findings, err)
			}
			findings, err = lint.Hardened(tracking(t, root, gofile))
			if err == nil || len(findings) != 0 {
				t.Fatalf("harden read outside file: %v, %v", findings, err)
			}
		})
	}
}

func TestLintAndHardenAcceptLocalSourceSymlinks(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"source.md": "hello!\n", "source.go": "package source\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body),
			0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, ext := range []string{"md", "go"} {
		if err := os.Symlink("source."+ext,
			filepath.Join(root, "link."+ext)); err != nil {
			t.Fatal(err)
		}
	}
	findings, err := described(t, config.Ruled("exclaim")).
		Run(tracking(t, root, "link.md"))
	if err != nil {
		t.Fatalf("local markdown link: %v", err)
	}
	found := false
	for _, finding := range findings {
		if finding.File() == "link.md" && finding.Rule() == "exclamation" {
			found = true
		}
	}
	if !found {
		t.Fatalf("local markdown link was not read: %v", findings)
	}
	if _, err := lint.Hardened(tracking(t, root, "link.go")); err != nil {
		t.Fatalf("local Go link: %v", err)
	}
}
