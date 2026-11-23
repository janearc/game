package toolchain_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/toolchain"
)

func TestExplainDoesNotReadGoModOutsideTree(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "go.mod")
	if err := os.WriteFile(outside, []byte("module x\ngo 1.99.0\n"),
		0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	err := toolchain.Explain(dir, "go1.27.4", errors.New("original failure"))
	if err == nil || strings.Contains(err.Error(), "1.99") {
		t.Fatalf("explain read an external go.mod: %v", err)
	}
}
