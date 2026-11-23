package keys_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"testing/fstest"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/keys"
)

// shuffled is the world with everything go list or the file system
// might list in another order, listed in one.
func shuffled(w *world, seed uint64) *world {
	mix := rand.New(rand.NewPCG(seed, seed))
	swap := func(list []string) {
		mix.Shuffle(len(list), func(i, j int) {
			list[i], list[j] = list[j], list[i]
		})
	}
	mix.Shuffle(len(w.pkgs), func(i, j int) {
		w.pkgs[i], w.pkgs[j] = w.pkgs[j], w.pkgs[i]
	})
	for i := range w.pkgs {
		pkg := &w.pkgs[i]
		for _, list := range [][]string{
			pkg.Deps, pkg.GoFiles, pkg.TestGoFiles, pkg.EmbedFiles,
		} {
			swap(list)
		}
	}
	swap(w.ask.Environ)
	return w
}

func TestPropAKeyDoesNotDependOnTheOrderGoListsThings(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		want := newWorld().keys(t)
		w := shuffled(newWorld(), rapid.Uint64().Draw(t, "seed"))
		got := w.keys(t)
		for name, key := range want {
			if got[name].Sum != key.Sum {
				t.Fatalf("%s keyed differently when listed in another order", name)
			}
		}
	})
}

func TestPropAnyByteOfAnInputFileMovesTheKey(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		w := newWorld()
		before := w.keys(t)["ex/a"]
		var files []string
		for _, in := range before.Inputs {
			if in.Kind >= keys.Source && in.Kind <= keys.Testdata {
				files = append(files, in.Name)
			}
		}
		name := rapid.SampledFrom(files).Draw(t, "file")
		data := slices.Clone(w.files[name].Data)
		at := rapid.IntRange(0, len(data)-1).Draw(t, "byte")
		data[at] ^= rapid.Byte().Filter(func(b byte) bool {
			return b != 0
		}).Draw(t, "flipped")
		w.files[name] = &fstest.MapFile{Data: data}
		if w.keys(t)["ex/a"].Sum == before.Sum {
			t.Fatalf("byte %d of %s changed and the key did not", at, name)
		}
	})
}

func TestPropAKeyDoesNotMoveFromItself(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		w := newWorld()
		w.version = rapid.String().Draw(t, "version")
		w.ask.Flags = rapid.SliceOf(rapid.String()).Draw(t, "flags")
		for _, key := range w.keys(t) {
			if moved := key.Moved(key); len(moved) != 0 {
				t.Fatalf("%s moved from itself: %v", key.Package, moved)
			}
		}
	})
}
