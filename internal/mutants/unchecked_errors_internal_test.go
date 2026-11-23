package mutants

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/contain"
)

func TestRemoveCopiesReportsEveryFailure(t *testing.T) {
	failure := errors.New("refused")
	var visited []string
	trees := []string{"/work/one", "/work/two"}
	err := removeCopies(trees, func(path string) error {
		visited = append(visited, path)
		if strings.HasSuffix(path, "one") {
			return failure
		}
		return nil
	})
	if !errors.Is(err, failure) || len(visited) != 4 {
		t.Fatalf("cleanup %v, visited %v", err, visited)
	}
	if !strings.Contains(err.Error(), "/work/one") ||
		!strings.Contains(err.Error(), "/work/tmp-one") {
		t.Fatalf("missing paths: %v", err)
	}
}

type refusedRestore struct{ writes int }

func (files *refusedRestore) Chmod(string, fs.FileMode) error { return nil }
func (files *refusedRestore) WriteFile(string, []byte, fs.FileMode) error {
	files.writes++
	if files.writes == 1 {
		return errors.New("mutation write failed")
	}
	return errors.New("restore failed")
}

func TestRestoreFailureStopsOtherMutants(t *testing.T) {
	tree := t.TempDir()
	source := filepath.Join(tree, "source.go")
	if err := os.WriteFile(source, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	jobs := []work{
		{mutant: Mutant{file: "source.go", source: []byte("first")}},
		{mutant: Mutant{file: "source.go", source: []byte("second")}},
	}
	files := &refusedRestore{}
	opts := Options{files: files, timeout: time.Second,
		quietFor: time.Hour, now: time.Now}
	result := runKept(context.Background(), []string{tree}, jobs, nil, opts)
	if len(result.outcomes) != 2 {
		t.Fatalf("outcomes: %+v", result.outcomes)
	}
	first, second := result.outcomes[0], result.outcomes[1]
	if first.state != "broken" ||
		!strings.Contains(first.failing, "restore failed") ||
		!strings.Contains(first.failing, "mutation write failed") {
		t.Fatalf("first: %+v", first)
	}
	if second.state != "stopped" || files.writes != 2 {
		t.Fatalf("second: %+v; writes: %d", second, files.writes)
	}
}

func TestFailedWarmWarnsBeforeContinuingSuite(t *testing.T) {
	where, err := contain.Locate(os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = list ]; then exit 9; fi\nexit 0\n"
	goPath := filepath.Join(bin, "go")
	if err := os.WriteFile(goPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	world, err := contain.Make(contain.Disk(), t.TempDir(),
		[]string{"PATH=" + bin}, where)
	if err != nil {
		t.Fatal(err)
	}
	defer world.Remove()
	tree := filepath.Join(world.Dir(), "worker")
	if err := os.Mkdir(tree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(scratchOf(tree), 0o755); err != nil {
		t.Fatal(err)
	}
	var lines []string
	opts := Options{world: world, timeout: time.Second, now: time.Now,
		tell: func(line string) { lines = append(lines, line) }}
	judge := &judging{ctx: context.Background(), tree: tree,
		opts: opts, passed: map[string]bool{}}
	if judge.suite(pkg{dir: ".", module: "."}) {
		t.Fatal("unexpected cancellation")
	}
	if !judge.passed["."] || len(lines) < 2 ||
		!strings.Contains(lines[0], "timing may include compilation") {
		t.Fatalf("passed %v, messages %v", judge.passed, lines)
	}
}

type failsRestoreAfterMutation struct{ writes int }

func (files *failsRestoreAfterMutation) Chmod(
	path string, mode fs.FileMode,
) error {
	return os.Chmod(path, mode)
}

func (files *failsRestoreAfterMutation) WriteFile(
	path string, body []byte, mode fs.FileMode,
) error {
	files.writes++
	if files.writes == 2 {
		return errors.New("restore refused")
	}
	return os.WriteFile(path, body, mode)
}

func TestSuccessfulMutantWithFailedRestoreStopsRun(t *testing.T) {
	where, err := contain.Locate(os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"),
		[]byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	world, err := contain.Make(contain.Disk(), t.TempDir(),
		[]string{"PATH=" + bin}, where)
	if err != nil {
		t.Fatal(err)
	}
	defer world.Remove()
	tree := filepath.Join(world.Dir(), "worker")
	if err := os.Mkdir(tree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(scratchOf(tree), 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(tree, "source.go")
	if err := os.WriteFile(source, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	jobs := []work{
		{mutant: Mutant{file: "source.go", source: []byte("first")},
			in: pkg{dir: ".", module: "."}},
		{mutant: Mutant{file: "source.go", source: []byte("second")},
			in: pkg{dir: ".", module: "."}},
	}
	files := &failsRestoreAfterMutation{}
	opts := Options{world: world, files: files, timeout: time.Second,
		quietFor: time.Hour, now: time.Now}
	result := runKept(context.Background(), []string{tree}, jobs, nil, opts)
	if len(result.outcomes) != 2 || result.outcomes[0].state != "broken" ||
		!strings.Contains(result.outcomes[0].failing,
			"restore refused") ||
		result.outcomes[1].state != "stopped" {
		t.Fatalf("outcomes: %+v", result.outcomes)
	}
	body, err := os.ReadFile(source)
	if err != nil || string(body) != "first" || files.writes != 2 {
		t.Fatalf("worker was reused: %q, %d writes, %v",
			body, files.writes, err)
	}
}

func TestCancelledCopyStillReportsCleanupFailure(t *testing.T) {
	cleanup := errors.New("cleanup refused")
	failure := errors.Join(context.Canceled, copyCleanupFailure{cleanup})
	jobs := []work{{mutant: Mutant{file: "source.go"}}}
	for _, bench := range []bool{false, true} {
		got := stoppedCopies(jobs, bench, failure)
		if len(got.broken) != 1 ||
			!strings.Contains(got.broken[0], cleanup.Error()) {
			t.Fatalf("bench %v: cleanup lost: %+v", bench, got)
		}
		if !bench && (len(got.outcomes) != 1 ||
			got.outcomes[0].state != "stopped") {
			t.Fatalf("unreached work: %+v", got.outcomes)
		}
	}
}
