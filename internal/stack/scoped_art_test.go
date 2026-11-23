package stack

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCardNameCannotEscapeMember(t *testing.T) {
	work := t.TempDir()
	member := filepath.Join(work, "m")
	if err := os.MkdirAll(filepath.Join(member, "art"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(member, ".game"), []byte("name ../../secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "secret.ansi"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(member, "art", "m.ansi"), []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	body, ok := (Options{work: work}).art(Named("m", ""))
	if !ok || string(body) != "inside" {
		t.Fatalf("got %q, %v", body, ok)
	}
}

func TestCardCannotFollowLinkOutsideMember(t *testing.T) {
	work := t.TempDir()
	art := filepath.Join(work, "m", "art")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret.ansi")
	if err := os.WriteFile(secret, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(art, "m.ansi")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if body, ok := (Options{work: work}).art(Named("m", "")); ok {
		t.Fatalf("read an outside card: %q", body)
	}
}
