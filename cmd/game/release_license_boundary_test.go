package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
)

func TestReleaseOptionsConfineProjectLicense(t *testing.T) {
	work := freshTree(t, "work", map[string]string{"a.txt": "hello\n"})
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := gamed(t, "license "+outside)
	_, err := release.Diff(work, releaseOptions("work", "unused", "v1", cfg))
	if err == nil || !strings.Contains(err.Error(), "must stay inside") {
		t.Fatalf("project license was not confined: %v", err)
	}
}
