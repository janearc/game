package patch_test

import (
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/count"
)

// a result names the patch it describes by its full path, and says it
// landed. the real git lays it: see patch_test.go for the reason.
func TestResultsNameThePatchesTheyDescribe(t *testing.T) {
	dir, root := member(t, map[string]string{"first.patch": first})
	results, err := lay(t, dir, root, false)
	if err != nil || len(results) != count.One {
		t.Fatalf("patch results: %v %v", results, err)
	}
	want := filepath.Join(root, "patches", "member", "first.patch")
	if results[count.First].Patch() != want || !results[count.First].Landed() {
		t.Fatalf("patch identity or result changed: %v", results)
	}
}
