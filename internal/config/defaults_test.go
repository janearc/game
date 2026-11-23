package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

// loadedBlock is the project p of a dotfile with these lines.
func loadedBlock(t *testing.T, lines string) config.Project {
	t.Helper()
	home, tree := t.TempDir(), t.TempDir()
	at := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(at, 0o755); err != nil {
		t.Fatal(err)
	}
	dot := filepath.Join(at, "config")
	if err := os.WriteFile(dot, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(tree, ".game")
	if err := os.WriteFile(game, []byte("name p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home, home, tree)
	if err != nil {
		t.Fatal(err)
	}
	mine, held := cfg.Mine()
	if !held {
		t.Fatal("no block for p")
	}
	return mine
}

// a road or a dist marked default is kept in its place in the list, and
// the block remembers which it is. a path may use vars.
func TestADefaultRoadAndDistAreMarked(t *testing.T) {
	mine := loadedBlock(t, "var D /srv/d\nproject p\n\troad /a\n"+
		"\troad default $D/b\n\troad /c\n\tdist /x\n\tdist default /y\n")
	if want := []string{"/a", "/srv/d/b", "/c"}; !slices.Equal(mine.Roads(), want) {
		t.Errorf("roads %q, want %q", mine.Roads(), want)
	}
	if want := []string{"/x", "/y"}; !slices.Equal(mine.Dists(), want) {
		t.Errorf("dists %q, want %q", mine.Dists(), want)
	}
	if mine.DefaultRoad() != "/srv/d/b" || mine.DefaultDist() != "/y" {
		t.Errorf("defaults %q and %q", mine.DefaultRoad(), mine.DefaultDist())
	}
}

// a block with no default has none, and a default on the only road is
// allowed.
func TestABlockMayHaveNoDefaultOrDefaultItsOnlyRoad(t *testing.T) {
	mine := loadedBlock(t, "project p\n\troad /a\n\tdist /x\n")
	if mine.DefaultRoad() != "" || mine.DefaultDist() != "" {
		t.Errorf("defaults %q and %q", mine.DefaultRoad(), mine.DefaultDist())
	}
	mine = loadedBlock(t, "project p\n\troad default /a\n")
	if mine.DefaultRoad() != "/a" || !slices.Equal(mine.Roads(), []string{"/a"}) {
		t.Errorf("default %q, roads %q", mine.DefaultRoad(), mine.Roads())
	}
}

// a second default road, or dist, in a block is refused at its line.
func TestASecondDefaultIsRefusedByLine(t *testing.T) {
	_, err := parsed("project p\n\troad default /a\n\troad default /b\n", true)
	if err == nil || !strings.HasPrefix(err.Error(), varsHere+":3: road: ") ||
		!strings.Contains(err.Error(), "second default road") {
		t.Errorf("refused as %v", err)
	}
	_, err = parsed("project p\n\tdist default /a\n\tdist default /b\n", true)
	if err == nil || !strings.Contains(err.Error(), "second default dist") {
		t.Errorf("refused as %v", err)
	}
}

// the default is the user's to choose, in the game config: a repository's
// .game that says one is refused by line.
func TestADefaultInAGameFileIsRefused(t *testing.T) {
	_, err := parsed("road default /a\n", false)
	if err == nil || !strings.HasPrefix(err.Error(), varsHere+":1: road: ") ||
		!strings.Contains(err.Error(), "the default is yours to choose") {
		t.Errorf("refused as %v", err)
	}
}

// a default with no path is refused by line, and says how to name a path
// called default.
func TestDefaultAloneIsRefused(t *testing.T) {
	for _, key := range []string{"road", "dist"} {
		_, err := parsed("project p\n\t"+key+" default\n", true)
		want := varsHere + ":2: " + key + ": default wants a path after " +
			"it, as in " + key + " default PATH; write ./default for a " +
			"path named default"
		if err == nil || err.Error() != want {
			t.Errorf("refused as %v, want %s", err, want)
		}
	}
	mine := loadedBlock(t, "project p\n\troad ./default\n")
	if !slices.Equal(mine.Roads(), []string{"./default"}) {
		t.Errorf("roads %q", mine.Roads())
	}
}
