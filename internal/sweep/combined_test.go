package sweep_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sweep"
)

type countingRunner struct {
	inner repo.Runner
	calls []string
}

func (run *countingRunner) Run(dir, stdin string, env, args []string) (string, error) {
	run.calls = append(run.calls, args[0])
	return run.inner.Run(dir, stdin, env, args)
}

// A value check sees the excluded file, while the sweep gives exactly the
// same ordered findings as a separate sweep, in one object traversal.
func TestTreeAndVisitsExcludedFilesOnce(t *testing.T) {
	mem := treeMem(t, map[string]string{
		"a.txt":      machinePath + " secret-value",
		"skip/b.txt": machinePath + " secret-value",
		"z.txt":      "secret-value",
	})
	run := &countingRunner{inner: mem}
	tree := repo.At("/work", run)
	want, err := sweep.Tree(tree, "HEAD", sweep.Never{}, "", nil, "skip/")
	if err != nil {
		t.Fatal(err)
	}
	run.calls = nil
	var visited []string
	got, err := sweep.TreeAnd(tree, "HEAD", sweep.Never{}, "", nil, func(path, body string) error {
		if strings.Contains(body, "secret-value") {
			visited = append(visited, path)
		}
		return nil
	}, "skip/")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sweep changed: got %v, want %v", got, want)
	}
	if !reflect.DeepEqual(visited, []string{"a.txt", "skip/b.txt", "z.txt"}) {
		t.Errorf("visitor saw %q", visited)
	}
	if !reflect.DeepEqual(run.calls, []string{"ls-tree", "cat-file"}) {
		t.Errorf("git calls %q", run.calls)
	}
}
