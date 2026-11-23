package patch_test

import (
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/patch"
)

// a stack whose directory has a glob's characters in its name still
// finds its member's patches, and only those: the name is a place, not
// a pattern.
func TestARootNamedLikeAPatternFindsItsOwnPatches(t *testing.T) {
	for _, name := range []string{"a[1]", "b[", "c*", "d?"} {
		holder := t.TempDir()
		root := filepath.Join(holder, name)
		writeIn(t, filepath.Join(root, "patches", "member"), "01.patch", first)
		// what the root's name would match as a pattern
		plain := filepath.Join(holder, "a1")
		writeIn(t, filepath.Join(plain, "patches", "member"), "99.patch", first)
		series, err := patch.Series(root, nil, "member")
		if err != nil || len(series) != count.One ||
			filepath.Base(series[count.First]) != "01.patch" ||
			!filepath.IsAbs(series[count.First]) {
			t.Errorf("%s: series %v, err %v", name, series, err)
		}
	}
}

// only files whose names end .patch are in a series: a directory so
// named is not one, nor is a note beside them.
func TestASeriesIsThePatchFilesAlone(t *testing.T) {
	_, root := member(t, map[string]string{"01.patch": first,
		"README": "notes\n", "02.patch/f": first})
	series, err := patch.Series(root, nil, "member")
	if err != nil || len(series) != count.One ||
		filepath.Base(series[count.First]) != "01.patch" {
		t.Errorf("series %v, err %v", series, err)
	}
}

// a member's patches that are a file, not a directory, are said to be
// wrong, not taken as none.
func TestPatchesThatAreAFileAreRefused(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "patches", "member"), first)
	series, err := patch.Series(root, nil, "member")
	if err == nil {
		t.Errorf("series %v from a file, want it refused", series)
	}
}
