package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailKeepsLineAndNewlineBehavior(t *testing.T) {
	for _, text := range []string{
		"", "\n", "\n\n\n", "one", "one\n", "one\n\n\n",
		"\none\n\ntwo\n", "a\r\nb\r\n", "a\x00b\nc",
		strings.Repeat("x", tailBlock*2+17) + "\nlast\n\n",
	} {
		for _, last := range []int{0, 1, 2, 4} {
			path := filepath.Join(t.TempDir(), "log")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
			if len(lines) > last {
				lines = lines[len(lines)-last:]
			}
			var want, got bytes.Buffer
			for _, line := range lines {
				fmt.Fprintln(&want, "  "+line)
			}
			tail(&got, path, last)
			if got.String() != want.String() {
				t.Errorf("text length %d, last %d: got %q, want %q",
					len(text), last, got.String(), want.String())
			}
		}
	}
}

func TestTailOfLargeLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	// A sparse prefix gives the log a large body without allocating it in
	// the test. Only its final two lines should be read and shown.
	if _, err := file.Seek(128<<20, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("\nolder\nfirst\nsecond\n\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	tail(&out, path, 2)
	if out.String() != "  first\n  second\n" {
		t.Fatalf("tail: %q", out.String())
	}
}
