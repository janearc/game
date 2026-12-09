package modules_test

import (
	"slices"
	"testing"

	"github.com/janearc/game/internal/modules"
)

// the Go files a search would read are those outside what it passes
// over: an ignored directory, testdata, vendor, a directory whose name
// starts with a dot or an underscore, and a file whose name starts with
// a dot, as gofmt passes it by.
func TestGoFilesAreThoseTheSearchWouldRead(t *testing.T) {
	t.Parallel()
	root := lay(t, map[string]string{
		"go.mod": modFor("example.com/root"), ".gitignore": "gen/\n",
		"a.go": "package a\n", "azazel/b.go": "package b\n",
		"gen/bad.go": "package gen\n", "testdata/t.go": "package t\n",
		"_hidden/h.go": "package h\n", ".dot/d.go": "package d\n",
		".skipped.go": "package a\n", "notes.txt": "not go\n",
	})
	gitInit(t, root)
	want := []string{"a.go", "azazel/b.go"}
	got, err := modules.GoFiles(root)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("go files %v, %v; want %v", got, err, want)
	}
}
