package sweep_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sweep"
)

// BenchmarkReleaseScan compares the former two reads with the shared read
// on a real local repository. Setup is outside the measured interval.
func BenchmarkReleaseScan(b *testing.B) {
	dir := b.TempDir()
	git := func(args ...string) {
		b.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q")
	body := []byte(strings.Repeat("some unremarkable text with ordinary words\n", 150))
	for i := 0; i < 500; i++ {
		name := filepath.Join(dir, fmt.Sprintf("file-%04d.txt", i))
		if err := os.WriteFile(name, body, 0600); err != nil {
			b.Fatal(err)
		}
	}
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid",
		"commit", "--no-gpg-sign", "-qm", "fixture")
	baked, err := sweep.Bake("salt", []string{"zorblax"})
	if err != nil {
		b.Fatal(err)
	}
	never := sweep.Baked(fstest.MapFS{"never/hashes": {Data: []byte(baked)}})
	tree := repo.At(dir, repo.Exec())
	inspect := func(_, body string) error { _ = strings.Contains(body, "not-a-setting"); return nil }
	b.Run("two reads", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := sweep.Tree(tree, "HEAD", never, "", nil); err != nil {
				b.Fatal(err)
			}
			if err := tree.Blobs("HEAD", nil, inspect); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("one read", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := sweep.TreeAnd(tree, "HEAD", never, "", nil, inspect); err != nil {
				b.Fatal(err)
			}
		}
	})
}
