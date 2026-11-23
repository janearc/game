package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildTargetKeepsLogInsideRepository(t *testing.T) {
	for _, mode := range []string{
		"traversal", "bin symlink", "log symlink", "internal log symlink",
	} {
		t.Run(mode, func(t *testing.T) {
			work := cleaned(t, "root", nil)
			outside := t.TempDir()
			name := "test-safe"
			victim := filepath.Join(outside, "victim.log")
			if mode == "traversal" {
				name = "test-/../../../victim"
				victim = filepath.Clean(filepath.Join(work.Dir(), "bin", name+".log"))
			}
			if err := os.WriteFile(victim, []byte("keep me"), 0o600); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "bin symlink":
				if err := os.Symlink(outside, work.Path("bin")); err != nil {
					t.Fatal(err)
				}
				name = "victim"
			case "log symlink", "internal log symlink":
				if mode == "internal log symlink" {
					victim = work.Path("inside-victim")
					if err := os.WriteFile(victim, []byte("keep me"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Mkdir(work.Path("bin"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(victim,
					work.Path("bin", name+".log")); err != nil {
					t.Fatal(err)
				}
			}
			cfg := gamed(t, "target "+name+" . :: true")
			if err := buildTarget(work, cfg, name, &bytes.Buffer{}); err == nil {
				t.Fatal("build accepted a log outside the repository")
			}
			body, err := os.ReadFile(victim)
			if err != nil || string(body) != "keep me" {
				t.Fatalf("outside file changed: %q, %v", body, err)
			}
		})
	}
}

func TestBuildTargetKeepsNestedLocalNames(t *testing.T) {
	work := cleaned(t, "root", nil)
	if err := os.MkdirAll(work.Path("bin", "group"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := gamed(t, "target group/name . :: true")
	if err := buildTarget(work, cfg, "group/name", &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(work.Path("bin", "group", "name.log")); err != nil {
		t.Fatal(err)
	}
}

func TestBuildTargetDoesNotTruncateHardLinkedLog(t *testing.T) {
	work := cleaned(t, "root", nil)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(work.Path("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(victim, work.Path("bin", "safe.log")); err != nil {
		t.Skipf("hard links unsupported: %v", err)
	}
	cfg := gamed(t, "target safe . :: true")
	if err := buildTarget(work, cfg, "safe", &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(victim)
	if err != nil || string(body) != "keep me" {
		t.Fatalf("hard-linked file changed: %q, %v", body, err)
	}
	info, err := os.Stat(work.Path("bin", "safe.log"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("log permissions changed: %v %v", info, err)
	}
}
