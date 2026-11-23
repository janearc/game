package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardLeavesAnUnreadableExistingHook(t *testing.T) {
	work := freshTree(t, "x", map[string]string{"a": "a\n"})
	hooks := filepath.Join(work.Dir(), "hooks")
	gitAt(t, work.Dir(), "config", "core.hooksPath", hooks)
	if err := os.Mkdir(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(hooks, "pre-push")
	original := []byte("#!/bin/sh\necho mine\n")
	if err := os.WriteFile(path, original, 0o200); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("the current user can read a write-only file")
	}
	if err := guard(work, "dist.git", &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "guard: read") {
		t.Fatalf("unreadable hook: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("hook changed: %q, %v", got, err)
	}
}

func TestGuardLeavesSymlinkedHookAlone(t *testing.T) {
	work := freshTree(t, "x", map[string]string{"a": "a\n"})
	hooks := filepath.Join(work.Dir(), "hooks")
	gitAt(t, work.Dir(), "config", "core.hooksPath", hooks)
	if err := os.Mkdir(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(hooks, "pre-push")
	target := filepath.Join(work.Dir(), "hook-target")
	original := []byte("#!/bin/sh\n" + hookMark + ". external\n")
	if err := os.WriteFile(target, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := guard(work, "dist.git", &out); err != nil ||
		!strings.Contains(out.String(), "is not game's") {
		t.Fatalf("linked hook: %v, %q", err, out.String())
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("linked target changed: %q, %v", got, err)
	}
}
