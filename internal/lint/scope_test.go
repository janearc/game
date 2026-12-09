package lint

import "testing"

// the findings of a lint run: files, and staticcheck's, which say their
// file in the text.
var scoped = []Finding{
	{file: "root.go", rule: "width"},
	{file: "azazel/a.go", rule: "width"},
	{file: "azazelx/b.go", rule: "width"},
	{file: "staticcheck", text: "azazel/a.go:3:1: unused"},
	{file: "staticcheck", text: "ferruccio/f.go:3:1: unused"},
	{file: "staticcheck", text: "staticcheck failed; incomplete"},
}

// InScope keeps the findings in the directory, whole elements only, and
// a staticcheck failure that names no file.
func TestInScopeKeepsTheDirectorysFindings(t *testing.T) {
	t.Parallel()
	got := InScope(scoped, "azazel")
	want := []int{1, 3, 5}
	if len(got) != len(want) {
		t.Fatalf("kept %d findings, want %d: %v", len(got), len(want), got)
	}
	for at, index := range want {
		if got[at] != scoped[index] {
			t.Errorf("finding %d is %v, want %v", at, got[at], scoped[index])
		}
	}
}

// the anti-test: the whole tree keeps every finding.
func TestAntiInScopeOfTheRootKeepsEveryFinding(t *testing.T) {
	t.Parallel()
	if got := InScope(scoped, "."); len(got) != len(scoped) {
		t.Errorf("kept %d of %d", len(got), len(scoped))
	}
}
