package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lint"
	"github.com/janearc/game/internal/release"
)

func quietFixture(t *testing.T, marker string) (string, string, string) {
	t.Helper()
	work := freshTree(t, "work", map[string]string{
		".game":               "name work\n# " + marker + "\n",
		".mutants":            marker + "\n",
		".game-other":         marker + "\n",
		".game5/project.game": "name work\n# " + marker + "\n",
		".game5/notes.md":     "Hello!\n",
		".game5/danger.go": "package work\nimport \"crypto/tls\"\n" +
			"var insecure = tls.Config{InsecureSkipVerify: true}\n",
		"ordinary.go": "package work\n",
	})
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"),
		[]byte("project work quiet\n    road /unused\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(t.TempDir(), "dist.git")
	gitAt(t, work.Dir(), "init", "-q", "--bare", dist)
	return work.Dir(), home, dist
}

func TestQuietLeavesGame5VisibleToLintAndHarden(t *testing.T) {
	dir, _, _ := quietFixture(t, "ordinary content")
	here := repoAt(dir)
	rules, err := lint.Describe([]config.Rule{config.Ruled("exclaim")})
	if err != nil {
		t.Fatal(err)
	}
	findings, err := rules.Run(here)
	if err != nil {
		t.Fatal(err)
	}
	var sawNote bool
	for _, finding := range findings {
		if finding.File() == ".game5/notes.md" &&
			finding.Rule() == "exclamation" {
			sawNote = true
		}
		if finding.File() == ".game" || finding.File() == ".mutants" {
			t.Fatalf("lint inspected a non-source file: %s", finding)
		}
	}
	if !sawNote {
		t.Fatalf("game5 markdown was not linted: %v", findings)
	}
	hardened, err := lint.Hardened(here)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range hardened {
		if finding.File() == ".game5/danger.go" {
			return
		}
	}
	t.Fatalf("game5 Go source was not hardened: %v", hardened)
}

func TestQuietSweepExcludesOnlyTheTwoExactFiles(t *testing.T) {
	marker := "/Us" + "ers/sensitive"
	dir, home, _ := quietFixture(t, marker)
	var out, errs bytes.Buffer
	code := runPzm([]string{"sweep"}, dir, home, home,
		strings.NewReader(""), &out, &errs)
	if code != exitFailed || !strings.Contains(out.String(), " in .game-other") ||
		!strings.Contains(out.String(), " in .game5/project.game") {
		t.Fatalf("sweep: %d, out %q, stderr %q", code, out.String(), errs.String())
	}
	if strings.Contains(out.String(), " in .game\n") ||
		strings.Contains(out.String(), " in .mutants\n") {
		t.Fatalf("quiet files were swept: %s", out.String())
	}
}

func TestQuietReleaseOmitsOnlyRequestedFiles(t *testing.T) {
	dir, home, dist := quietFixture(t, "ordinary content")
	cfg, err := config.Load(home, home, dir)
	if err != nil {
		t.Fatal(err)
	}
	here := repoAt(dir)
	result, err := release.Prepare(here, releaseOptions("work", dist, "v1", cfg))
	if err != nil {
		t.Fatal(err)
	}
	files := gitAt(t, dir, "ls-tree", "-r", "--name-only", result.Tree())
	for _, name := range []string{".game", ".mutants"} {
		for _, line := range strings.Split(files, "\n") {
			if line == name {
				t.Errorf("quiet release included %s", name)
			}
		}
	}
	if !strings.Contains(files, ".game5/project.game") ||
		!strings.Contains(files, ".game-other") {
		t.Fatalf("quiet release omitted unrelated files: %s", files)
	}
}
