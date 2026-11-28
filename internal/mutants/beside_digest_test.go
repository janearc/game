package mutants_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/mutants"
)

// besideModule is a module with a library beside it by a replace, and
// the digest a run gives of what lies beside it, with the copies
// made in a folder of the test's own.
func besideDigest(t *testing.T, parent string) string {
	t.Helper()
	var digest string
	opts := quick(t).Placing(t.TempDir()).Outside(func(got string,
		err error) {
		if err != nil {
			t.Error(err)
		}
		digest = got
	})
	if _, err := runBefore(t, context.Background(),
		filepath.Join(parent, "m"), opts); err != nil {
		t.Fatal(err)
	}
	return digest
}

// beside makes a module m that replaces a library lib lying outside it.
func beside(t *testing.T) string {
	t.Helper()
	parent := resolvedRoot(t)
	write(t, parent, "lib/go.mod", "module example.com/lib\n\ngo 1.27\n")
	write(t, parent, "lib/lib.go",
		"package lib\n\nfunc One() int { return 1 }\n")
	write(t, parent, "m/go.mod", "module m\n\ngo 1.27\n\n"+
		"require example.com/lib v0.0.0\n\n"+
		"replace example.com/lib => ../lib\n")
	write(t, parent, "m/m.go", "package m\n\nimport \"example.com/lib\"\n\n"+
		"func Two() int { return lib.One() + 1 }\n")
	write(t, parent, "m/m_test.go", "package m\n\nimport \"testing\"\n\n"+
		"func TestTwo(t *testing.T) {\n\tif Two() != 2 {\n\t\t"+
		"t.Fatal(Two())\n\t}\n}\n")
	return parent
}

// a module replaced by a directory outside the tree is keyed by path
// alone in the test key, so the run digests what it copied from there:
// editing the library changes the digest, and the same bytes give the
// same one in a run of their own.
func TestEditingAReplacedDirectoryChangesTheDigest(t *testing.T) {
	t.Parallel()
	parent := beside(t)
	before := besideDigest(t, parent)
	if before == "" || before != besideDigest(t, parent) {
		t.Fatalf("the digest of unchanged bytes was %q", before)
	}
	write(t, parent, "lib/lib.go",
		"package lib\n\nfunc One() int { return 2 }\n")
	if after := besideDigest(t, parent); after == before || after == "" {
		t.Errorf("an edit beside the tree left the digest %q", after)
	}
}

// the anti-test: a run with nothing beside the tree has no digest to
// add to a key.
func TestATreeWithNothingBesideItHasNoDigest(t *testing.T) {
	t.Parallel()
	root := fixture(t, "")
	var said = "unset"
	opts := quick(t).Outside(func(got string, err error) {
		if err != nil {
			t.Error(err)
		}
		said = got
	})
	if _, err := runBefore(t, context.Background(), root, opts); err != nil {
		t.Fatal(err)
	}
	if said != "" {
		t.Errorf("a tree with nothing beside it had the digest %q", said)
	}
}

// the digest is of the bytes and not of where they lie: the same
// files in another folder have the same digest, and a file added or a
// link moved changes it.
func TestADigestIsOfWhatIsInTheDirectoryNotWhereItIs(t *testing.T) {
	t.Parallel()
	one, other := t.TempDir(), t.TempDir()
	for _, dir := range []string{one, other} {
		write(t, dir, "a.go", "package a\n")
	}
	first, err := mutants.DigestOf([]string{one})
	second, err2 := mutants.DigestOf([]string{other})
	if err != nil || err2 != nil || first != second {
		t.Fatalf("the same files digest %q and %q (%v %v)", first, second,
			err, err2)
	}
	write(t, other, "b.go", "package a\n")
	if third, _ := mutants.DigestOf([]string{other}); third == first {
		t.Error("a file added left the digest the same")
	}
	if err := os.Symlink("a.go", filepath.Join(one, "l.go")); err != nil {
		t.Fatal(err)
	}
	if linked, _ := mutants.DigestOf([]string{one}); linked == first {
		t.Error("a link added left the digest the same")
	}
}
