package reach_test

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/janearc/game/internal/reach"
)

// BenchmarkSnapshotManyFunctions measures a generated file with many small
// functions, as a generated Go source file can have.
func BenchmarkSnapshotManyFunctions(b *testing.B) {
	var source strings.Builder
	source.WriteString("package generated\n")
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&source, "func F%d() int { return %d }\n", i, i)
	}
	name := "generated.go"
	tree := fstest.MapFS{name: {Data: []byte(source.String())}}
	key := keyOf(name)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := reach.Snapshot(tree, key); err != nil {
			b.Fatal(err)
		}
	}
}
