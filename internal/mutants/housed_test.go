package mutants_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
)

// housing keeps where a run says its own folder is, and whether the
// folder was there when it was said.
type housing struct {
	lock  sync.Mutex
	dirs  []string
	stood bool
}

// keep keeps one folder, and looks at it.
func (got *housing) keep(dir string) {
	got.lock.Lock()
	defer got.lock.Unlock()
	got.dirs = append(got.dirs, dir)
	info, err := os.Stat(dir)
	got.stood = err == nil && info.IsDir()
}

// TestARunSaysWhereItsOwnFolderIs: the lanes clear it if the run dies.
func TestARunSaysWhereItsOwnFolderIs(t *testing.T) {
	note := placed(t)
	got := &housing{}
	root := containedModule(t, homeWriterTest)
	_, err := runBefore(t, context.Background(), root,
		quick(t).Housing(got.keep))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.dirs) != count.One || !got.stood {
		t.Fatalf("the run said %v, there: %v", got.dirs, got.stood)
	}
	dir := got.dirs[count.First]
	name := filepath.Base(dir)
	if filepath.Dir(dir) != note.place ||
		!strings.HasPrefix(name, contain.Lead) {
		t.Fatalf("the run's folder is %s, not one of its own in %s", dir,
			note.place)
	}
}

// shutting makes a worker's scratch folder in the run's folder before
// the run makes it, and makes it so nothing can be made in it.
type shutting struct{}

// shut is the run's own folder told, with the first worker's scratch
// folder shut in it.
func (shutting) shut(dir string) {
	os.Mkdir(filepath.Join(dir, "tmp-worker0"), 0o500)
}

// TestAGoTestWithNoScratchFolderIsABrokenSuite: each go test has a temp
// folder of its own in its worker's, and one that cannot be made breaks
// the suite rather than running with no temp folder at all.
func TestAGoTestWithNoScratchFolderIsABrokenSuite(t *testing.T) {
	placed(t)
	root := containedModule(t, homeWriterTest)
	report, err := runBefore(t, context.Background(), root,
		quick(t).Housing(shutting{}.shut))
	if err != nil {
		t.Fatal(err)
	}
	broken := report.Broken()
	if len(broken) != count.One ||
		!strings.Contains(broken[count.First], "permission denied") {
		t.Fatalf("a suite with no scratch folder: broken %q", broken)
	}
}

// TestARunWithNoFolderSaysNone is the anti-test: a run whose folder was
// never made says no folder.
func TestARunWithNoFolderSaysNone(t *testing.T) {
	placed(t)
	bin := t.TempDir()
	script := []byte("#!/bin/sh\nexit 1\n")
	if err := os.WriteFile(filepath.Join(bin, "go"), script,
		0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got := &housing{}
	_, err := runBefore(t, context.Background(), fixture(t, ""),
		quick(t).Housing(got.keep))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.dirs) != count.Nothing {
		t.Fatalf("a run with no folder said %v", got.dirs)
	}
}
