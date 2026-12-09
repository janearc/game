package keys_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/keys"
)

// nestedFiles is a repository whose module b, nested in it, imports a of
// the root module by replace ../; c is a root package b does not link.
var nestedFiles = map[string]string{
	"go.mod": "module example.com/root\n\ngo 1.22\n",
	"a/a.go": "package a\n\n// A is one.\nfunc A() int { return 1 }\n",
	"c/c.go": "package c\n\n// C is three.\nfunc C() int { return 3 }\n",
	"b/go.mod": "module example.com/b\n\ngo 1.22\n\n" +
		"require example.com/root v0.0.0\n\n" +
		"replace example.com/root => ../\n",
	"b/b.go": "package b\n\nimport \"example.com/root/a\"\n\n" +
		"// B is a's one.\nfunc B() int { return a.A() }\n",
	"b/b_test.go": "package b\n\nimport \"testing\"\n\n" +
		"func TestB(t *testing.T) {\n\tif B() != 1 {\n\t\tt.Fail()\n\t}\n}\n",
}

// planted writes files under dir.
func planted(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		at := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// nestedKey is b's key, its files read from top and go asked in b.
func nestedKey(t *testing.T, top, module string) keys.Key {
	t.Helper()
	made, err := keys.ForIn(os.DirFS(top), top, keys.Go(),
		filepath.Join(top, module), keys.Asked{})
	if err != nil || len(made) != 1 {
		t.Fatalf("keys: %v %v", made, err)
	}
	return made[0]
}

// keyed from the repository root, b is seen whole: not unseen, its key
// moved by an edit to a, which it links, and not by one to c.
func TestANestedModuleIsKeyedFromTheRepository(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	planted(t, root, nestedFiles)
	before := nestedKey(t, root, "b")
	if before.Unversioned() {
		t.Fatalf("b is unseen: %v", before.Inputs)
	}
	planted(t, root, map[string]string{"c/c.go": "package c\n\n" +
		"// C is four.\nfunc C() int { return 4 }\n"})
	if after := nestedKey(t, root, "b"); after.Sum != before.Sum {
		t.Errorf("an edit to c moved b: %v", after.Moved(before))
	}
	planted(t, root, map[string]string{"a/a.go": "package a\n\n" +
		"// A is one.\nfunc A() int { return 2 - 1 }\n"})
	if after := nestedKey(t, root, "b"); after.Sum == before.Sum {
		t.Error("an edit to a left b's key as it was")
	}
}

// the anti-test: keyed with the module as its own tree, as before, b
// is unseen; and a replace to a directory outside the repository is
// unseen still, keyed from the repository.
func TestAntiWhatIsOutsideTheTreeIsUnseen(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	planted(t, root, nestedFiles)
	made, err := keys.For(os.DirFS(filepath.Join(root, "b")), keys.Go(),
		filepath.Join(root, "b"), keys.Asked{})
	if err != nil || len(made) != 1 || !made[0].Unversioned() {
		t.Errorf("b keyed alone: %v %v", made, err)
	}
	outer := t.TempDir()
	planted(t, outer, nestedFiles)
	repo := filepath.Join(outer, "repo")
	planted(t, repo, map[string]string{
		"go.mod": "module example.com/other\n\ngo 1.22\n",
		"b/go.mod": "module example.com/b\n\ngo 1.22\n\n" +
			"require example.com/root v0.0.0\n\n" +
			"replace example.com/root => ../../\n",
		"b/b.go":      nestedFiles["b/b.go"],
		"b/b_test.go": nestedFiles["b/b_test.go"]})
	if key := nestedKey(t, repo, "b"); !key.Unversioned() {
		t.Errorf("a replace outside the repository is seen: %v", key.Inputs)
	}
}
