package priority

import (
	"strings"
	"testing"
)

func TestJobDigestBindsDirectoryAndArgumentBoundaries(t *testing.T) {
	dir := t.TempDir()
	one, summary, err := Describe("gpu", dir, []string{"render", "a b"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, `"render" "a b"`) ||
		!strings.Contains(summary, "gpu lane") {
		t.Fatalf("approval summary %q", summary)
	}
	two, _, err := Describe("gpu", dir, []string{"render", "a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if one == two {
		t.Fatal("different requests had the same digest")
	}
	three, _, err := Describe("gpu", t.TempDir(), []string{"render", "a b"})
	if err != nil || one == three {
		t.Fatalf("different directories had the same digest: %v", err)
	}
}

func TestApprovalSummaryEscapesControlCharacters(t *testing.T) {
	_, summary, err := Describe("gpu", t.TempDir(), []string{"render", "x\n\x1b[2J"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(summary, "\x1b") ||
		!strings.Contains(summary, `x\n\x1b[2J`) {
		t.Fatalf("unsafe approval summary %q", summary)
	}
}
