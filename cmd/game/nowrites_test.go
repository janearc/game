package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// listing is every path under a folder, relative to it.
func listing(t *testing.T, root string) map[string]bool {
	t.Helper()
	found := map[string]bool{}
	filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		if err == nil {
			rel, _ := filepath.Rel(root, path)
			found[rel] = true
		}
		return nil
	})
	return found
}

// a bare run writes under the repository only in .game5/testing/results,
// writes nothing beside the repository, leaves nothing in the home it
// was given, and never writes .game5/testing/mutants, which is where
// people's reasons are kept. its copies are in the cache folder it was
// given, and are gone when it ends.
func TestARunWritesOnlyTheResultsAndItsCacheCopies(t *testing.T) {
	t.Parallel()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "mix")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":            "module mix\n\ngo 1.26\n",
		"fast/fast.go":      "package fast" + mixSource,
		"fast/fast_test.go": mixFastTests,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	home, cache := t.TempDir(), stopPlace(t)
	before := listing(t, dir)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "mutants")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), asMain+"=1", "GAME_HOME="+t.TempDir(),
		"HOME="+home, "TMPDIR="+cache)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	ends := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { ends <- cmd.Wait() }()
	select {
	case <-ends:
	case <-time.After(bareWait):
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		t.Fatalf("the run never ended:\n%s", out.String())
	}
	for path := range listing(t, dir) {
		if before[path] || path == ".game5" || strings.HasPrefix(path,
			filepath.Join(".game5", "testing", "results")) ||
			strings.HasPrefix(path, ".game5/testing") &&
				len(strings.Split(path, "/")) <= 3 {
			continue
		}
		t.Errorf("the run wrote %s in the repository", path)
	}
	if _, err := os.Stat(filepath.Join(dir, ".game5", "testing",
		"mutants")); err == nil {
		t.Error("the run wrote .game5/testing/mutants")
	}
	if beside := listing(t, parent); len(beside) != len(listing(t, dir))+
		1 {
		t.Errorf("the run wrote beside the repository: %v", beside)
	}
	for _, file := range regularFiles(t, home) {
		// game keeps its lanes and go its build cache and telemetry
		// counts in a home's caches
		if !strings.Contains(file, "/Library/Caches/") &&
			!strings.Contains(file, "Application Support/go/") {
			t.Errorf("the run left %s in its home", file)
		}
	}
	if files := regularFiles(t, cache); len(files) != 0 {
		t.Errorf("the run left its copies in the cache: %v", files)
	}
}

// regularFiles is the files under a folder.
func regularFiles(t *testing.T, root string) []string {
	t.Helper()
	var found []string
	filepath.WalkDir(root, func(path string, entry fs.DirEntry,
		err error) error {
		if err == nil && entry.Type().IsRegular() {
			found = append(found, path)
		}
		return nil
	})
	return found
}
