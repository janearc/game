package release_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/release"
)

func TestBelowGame5FindsSettingsAndVariables(t *testing.T) {
	work := belowRepo(t, map[string]string{
		".game5/omissions/paths.game":      "sub/reports\nsub/drafts\n",
		".game5/excludes/paths.game":       "sub/cache\n",
		".game5/sweep/allow.game":          "allow sub/README.md emails author\n",
		".game":                            "name x\n",
		"sub/.game5/vars/paths.game":       "FOLDER reports\n",
		"sub/.game5/omissions/docs.game":   "$FOLDER\n",
		"sub/.game5/excludes/cache.game":   "cache\n",
		"sub/.game5/sweep/allow.game":      "allow README.md emails author\n",
		"sub/.game5/project.game":          "omit drafts\n",
		"sub/.game5/testing/ignored.game":  "omit do-not-read\n",
		"sub/.game5/unknown/ignored.game":  "omit do-not-read\n",
		"sub/.game5/omissions/ignored.txt": "do-not-read\n",
	})
	unread := unreadOf(t, work, plain())
	joined := ""
	for _, line := range unread {
		joined += line.String() + "\n"
	}
	for _, want := range []string{
		"sub/.game5/omissions/docs.game: omit reports",
		"say there: omit sub/reports",
		"sub/.game5/excludes/cache.game: exclude cache",
		"say there: exclude sub/cache",
		"sub/.game5/sweep/allow.game: sweep allow README.md emails author",
		"say there: sweep allow sub/README.md emails author",
		"sub/.game5/project.game: omit drafts",
		"say there: omit sub/drafts",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	if len(unread) != 4 {
		t.Fatalf("unexpected findings: %s", joined)
	}
	covered := plain().Omitting([]string{"sub/reports", "sub/drafts"}).
		Swept(sworn, []string{"sub/cache"},
			map[string][]string{"sub/README.md": {"emails", "author"}})
	if got := unreadOf(t, work, covered); len(got) != 0 {
		t.Fatalf("covered settings: %v", got)
	}
	home := t.TempDir()
	cfg, err := config.Load(home, home, work.Dir())
	if err != nil {
		t.Fatal(err)
	}
	fromGame5 := plain().Omitting(cfg.Omit()).
		Swept(sworn, cfg.Exclude(), cfg.SweepAllow())
	if got := unreadOf(t, work, fromGame5); len(got) != 0 {
		t.Fatalf("top-level .game5 settings did not cover nested settings: %v", got)
	}
	if got := unreadOf(t, work,
		plain().Omitting([]string{"sub"})); len(got) != 0 {
		t.Fatalf("omitted folder: %v", got)
	}
}

func TestBelowGame5FailsOnInvalidSettingsAndIgnoresUntrackedStack(
	t *testing.T,
) {
	work := belowRepo(t, map[string]string{
		".game": "name x\n", ".gitignore": "bin/\n",
		"sub/.game5/sweep/bad.game": "deny README.md\n",
	})
	if _, err := release.Below(work, plain()); err == nil ||
		!strings.Contains(err.Error(), "sub/.game5/sweep/bad.game") {
		t.Fatalf("invalid nested setting: %v", err)
	}
	if got := unreadOf(t, work,
		plain().Omitting([]string{"sub"})); len(got) != 0 {
		t.Fatalf("omitted folder: %v", got)
	}
	stack := filepath.Join(work.Dir(), "bin", "stack", "member",
		".game5", "omissions")
	if err := os.MkdirAll(stack, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stack, "secret.game"),
		[]byte("private\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := unreadOf(t, work,
		plain().Omitting([]string{"sub"})); len(got) != 0 {
		t.Fatalf("untracked stack inspected: %v", got)
	}
}

func TestBelowGame5IgnoresCommittedSymlink(t *testing.T) {
	work := belowRepo(t, map[string]string{
		".game":      "name x\n",
		"sub/drafts": "keep\n",
	})
	dir := filepath.Join(work.Dir(), "sub", ".game5", "omissions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../drafts",
		filepath.Join(dir, "link.game")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work.Dir(), "add", "sub/.game5/omissions/link.game")
	gitIn(t, work.Dir(), "commit", "-q", "-m", "symlink fixture")
	if unread := unreadOf(t, work, plain()); len(unread) != 0 {
		t.Fatalf("a symlink is not a .game5 setting: %v", unread)
	}
}
