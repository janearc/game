package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type brokenVerifyOutput struct{ err error }

func (out brokenVerifyOutput) Write([]byte) (int, error) { return 0, out.err }

func TestVerifyStopsBeforeWorkWhenEventCannotBeWritten(t *testing.T) {
	dir := t.TempDir()
	mod := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(mod, []byte("module example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeErr := errors.New("event pipe closed")
	err := verifyWith(repoAt(dir), blankConfig(), notRun(t),
		brokenVerifyOutput{writeErr})
	if !errors.Is(err, writeErr) ||
		!strings.Contains(err.Error(), "writing verify event") {
		t.Fatalf("verify returned %v", err)
	}
}

func TestVerifyPreservesWorkAndEventErrors(t *testing.T) {
	writeErr := errors.New("event pipe closed")
	workErr := errors.New("test failed")
	say := told{json.NewEncoder(brokenVerifyOutput{writeErr})}
	err := say.failed("test", workErr)
	if !errors.Is(err, workErr) || !errors.Is(err, writeErr) {
		t.Fatalf("verify lost an error: %v", err)
	}
}
