package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadyPreviewDoesNotRunHooks(t *testing.T) {
	work, road := readyFixture(t)
	gitAt(t, work, "push", "-q", "origin", "rc")
	readyFile(t, work, ".game", "name x\n")
	marker := filepath.Join(t.TempDir(), "ready-hook-ran")
	lines := []string{"var HOOKFILE " + marker}
	lines = append(lines, block("x", road, "")...)
	lines = append(lines, `hook ready :: touch "$HOOKFILE"`,
		`hook trees :: touch "$HOOKFILE"`)
	home := homeHolding(t, lines...)
	for _, args := range [][]string{{"ready"}, {"ready", "--all"}, {"ready", "--dry-run"}} {
		var out, errs bytes.Buffer
		child := gameIn(t, work, home, &out, &errs, args...)
		if code := endedWith(t, child.Run()); code != exitOK {
			t.Fatalf("%s exit %d: %s\n%s", strings.Join(args, " "), code, &out, &errs)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("%s ran the ready hook: %v", strings.Join(args, " "), err)
		}
	}
	var out, errs bytes.Buffer
	child := gameIn(t, work, home, &out, &errs, "trees")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("trees exit %d: %s\n%s", code, &out, &errs)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("control hook did not run: %v", err)
	}
}
