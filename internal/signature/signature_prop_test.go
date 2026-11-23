package signature_test

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/signature"
)

// drawnFiles is files drawn under a few directories, of a few endings,
// some binary, some with the same path twice.
func drawnFiles(t *rapid.T) []signature.File {
	dirs := rapid.SampledFrom([]string{".", "a", "a/b", "c"})
	names := rapid.SampledFrom([]string{"x.go", "x_test.go", "y.md",
		"z.sh", "w.txt", ".game"})
	one := rapid.Custom(func(t *rapid.T) signature.File {
		binary := rapid.Bool().Draw(t, "binary")
		lines := rapid.IntRange(count.Nothing, 200).Draw(t, "lines")
		if binary {
			lines = count.Nothing
		}
		path := dirs.Draw(t, "dir") + "/" + names.Draw(t, "name")
		return signature.File{Path: path,
			Lines: lines, Binary: binary}
	})
	return rapid.SliceOf(one).Draw(t, "files")
}

func TestPropTotalsAreTheSumOfTheParts(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		files := drawnFiles(t)
		sig := signature.Build(files)
		var lines, filed, binary, packages, spread int
		var byLang [signature.Languages]int
		for _, dir := range sig.Dirs {
			lines += dir.Sum()
			filed += dir.Files
			binary += dir.Binary
			for lang := range signature.Language(signature.Languages) {
				byLang[lang] += dir.Lines[lang]
			}
			if dir.IsPackage() {
				packages++
			}
		}
		for _, n := range sig.Spread {
			spread += n
		}
		want := count.Nothing
		for _, file := range files {
			want += file.Lines
		}
		if lines != sig.Total.Sum() || lines != want ||
			filed != len(files) || filed != sig.Total.Files ||
			binary != sig.Total.Binary || byLang != sig.Total.Lines ||
			packages != sig.Packages || spread != sig.Packages {
			t.Fatalf("parts and total differ: %+v", sig)
		}
	})
}

func TestPropOrderDoesNotChangeTheSignature(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		files := drawnFiles(t)
		want := signature.Build(files).Markdown()
		shuffled := slices.Clone(files)
		slices.Reverse(shuffled)
		if signature.Build(shuffled).Markdown() != want {
			t.Fatal("order changed the signature")
		}
	})
}
