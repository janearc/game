package mutants_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
)

// resolvedRoot is a new folder with its links resolved, as Run resolves
// its root.
func resolvedRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// a module that finds a stack member beside it, by a relative replace,
// has its mutants run and killed, not broken for want of the member. the
// copies are made in a folder of the test's own.
func TestRunFindsWhatIsBeside(t *testing.T) {
	t.Parallel()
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
	report, err := runBefore(t, context.Background(),
		filepath.Join(parent, "m"), quick(t).Placing(t.TempDir()))
	counts := map[string]int{}
	for _, outcome := range report.Outcomes() {
		counts[outcome.State()]++
	}
	if err != nil || len(report.Broken()) != count.Nothing ||
		!count.Positive(counts["killed"]) ||
		counts["killed"] != len(report.Outcomes()) {
		t.Errorf("%v, broken %q, counts %v", err, report.Broken(), counts)
	}
}

// a replace that holds the tree is refused, said as the tree not copied,
// and no mutant is run; the folder it would have been copied from is
// left as it was.
func TestRunRefusesAReplaceThatHoldsTheTree(t *testing.T) {
	t.Parallel()
	parent := resolvedRoot(t)
	write(t, parent, "m/go.mod", "module m\n\ngo 1.27\n\n"+
		"replace example.com/up => ../\n")
	write(t, parent, "m/m.go", "package m\n\nfunc One() int { return 1 }\n")
	write(t, parent, "m/m_test.go", "package m\n\nimport \"testing\"\n\n"+
		"func TestOne(t *testing.T) {\n\tif One() != 1 {\n\t\t"+
		"t.Fatal(One())\n\t}\n}\n")
	report, err := runBefore(t, context.Background(),
		filepath.Join(parent, "m"), quick(t).Placing(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	broken := report.Broken()
	if len(broken) != count.One || !strings.HasPrefix(broken[count.First],
		"copying the tree: .: go.mod replaces a module with ../, "+
			"which holds the tree") || len(report.Outcomes()) != count.Nothing {
		t.Errorf("broken %q, %d outcomes", broken, len(report.Outcomes()))
	}
}
