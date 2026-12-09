package modules_test

import (
	"testing"

	"github.com/janearc/game/internal/modules"
)

// slayerLike is a repository whose nested module's path extends the
// root's, from a directory that is not the end of its path, beside a
// nested module of a path of its own and one whose go.mod names none.
var slayerLike = []modules.Module{
	{Rel: modules.Root, Path: "github.com/janearc/slayer"},
	{Rel: "tools/azazel", Path: "github.com/janearc/slayer/azazel"},
	{Rel: "native", Path: "example.com/native"},
	{Rel: "nameless"},
}

// the module of the longest path holds what it extends, whatever its
// directory; the root holds the rest of its own path.
func TestOfPathPicksTheLongestPath(t *testing.T) {
	t.Parallel()
	for path, want := range map[string][2]string{
		"github.com/janearc/slayer":              {modules.Root, "."},
		"github.com/janearc/slayer/a/b":          {modules.Root, "a/b"},
		"github.com/janearc/slayer/azazel":       {"tools/azazel", "."},
		"github.com/janearc/slayer/azazel/sub/y": {"tools/azazel", "sub/y"},
		"example.com/native/n.go":                {"native", "n.go"},
	} {
		owner, rest, owned := modules.OfPath(slayerLike, path)
		if !owned || owner.Rel != want[0] || rest != want[1] {
			t.Errorf("%s: %q %q %v, want %v", path, owner.Rel, rest, owned,
				want)
		}
	}
}

// the anti-test: a path of no module, one that only begins like a
// module's, and one a nameless module might be thought to hold, are held
// by none.
func TestAntiOfPathHoldsNoStranger(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"example.com/other/x", "example.com/nativex",
		"nameless/x", ""} {
		if owner, rest, owned := modules.OfPath(slayerLike, path); owned {
			t.Errorf("%q is held by %q as %q", path, owner.Rel, rest)
		}
	}
}
