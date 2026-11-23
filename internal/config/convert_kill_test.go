package config_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/janearc/game/internal/config"
)

// a blank line between two comments of one setting stays between them.
func TestConvertKeepsABlankLineBetweenComments(t *testing.T) {
	_, done := converted(t, t.TempDir(), "name x\n# one\n\n# two\nstack p a\n")
	text, _ := textOf(done, ".game5/stack/members.game")
	if want := "# one\n\n# two\np a\n"; text != want {
		t.Errorf("wrote %q, want %q", text, want)
	}
}

// the anti-test: comments with no blank between have none put in.
func TestAntiConvertKeepsABlankLineBetweenComments(t *testing.T) {
	_, done := converted(t, t.TempDir(), "name x\n# one\n# two\nstack p a\n")
	text, _ := textOf(done, ".game5/stack/members.game")
	if want := "# one\n# two\np a\n"; text != want {
		t.Errorf("wrote %q, want %q", text, want)
	}
}

// a name keeps a to z and 0 to 9 and drops the characters either side of
// them, whatever they are.
func TestConvertNameKeepsItsEdges(t *testing.T) {
	_, done := converted(t, t.TempDir(),
		"target 0/9: . :: y\ntarget a`z{ . :: x\ntarget az09 . :: z\n"+
			"target !q . :: w\n")
	want := []string{".game5/targets/az.game", ".game5/targets/09.game",
		".game5/targets/az09.game", ".game5/targets/q.game"}
	got := pathsOf(done)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("wrote %v, want %v", got, want)
	}
}

// the anti-test: a name of the edges only is the key's.
func TestAntiConvertNameKeepsItsEdges(t *testing.T) {
	_, done := converted(t, t.TempDir(), "target `{/: . :: x\n")
	if got := pathsOf(done); !slices.Equal(got,
		[]string{".game5/targets/target.game"}) {
		t.Errorf("wrote %v", got)
	}
}

// a hundred runs of names are numbered to three places, so they sort as
// said.
func TestConvertNumbersToTheWidthOfTheRuns(t *testing.T) {
	_, done := converted(t, t.TempDir(), runsGame(100))
	got := pathsOf(done)
	if !slices.Contains(got, ".game5/targets/001-t099.game") ||
		!slices.Contains(got, ".game5/targets/100-t000.game") {
		t.Errorf("wrote %v", got)
	}
}

// the anti-test: ninety-nine runs are numbered to two places.
func TestAntiConvertNumbersToTheWidthOfTheRuns(t *testing.T) {
	_, done := converted(t, t.TempDir(), runsGame(99))
	got := pathsOf(done)
	if !slices.Contains(got, ".game5/targets/01-t098.game") ||
		!slices.Contains(got, ".game5/targets/99-t000.game") {
		t.Errorf("wrote %v", got)
	}
}

// runsGame is a .game of one target to each of n names, in descending
// order, so they cannot be grouped in the order said.
func runsGame(n int) string {
	var game strings.Builder
	for i := n - 1; i >= 0; i-- {
		fmt.Fprintf(&game, "target t%03d . :: x\n", i)
	}
	return game.String()
}

// comments before the first setting and after the last are kept in
// project.game when no setting goes there.
func TestConvertKeepsHeaderAndFooterOfAFolderOnlyGame(t *testing.T) {
	_, done := converted(t, t.TempDir(), "# top\nstack p a\n# end\n")
	text, held := textOf(done, ".game5/project.game")
	if want := "# top\n\n# end\n"; !held || text != want {
		t.Errorf("wrote %q (%v), want %q", text, held, want)
	}
}

// the anti-test: a .game with no comments and only folders has no
// project.game.
func TestAntiConvertKeepsHeaderAndFooterOfAFolderOnlyGame(t *testing.T) {
	_, done := converted(t, t.TempDir(), "stack p a\n")
	if _, held := textOf(done, ".game5/project.game"); held {
		t.Errorf("wrote a project.game: %v", pathsOf(done))
	}
}

// what is written has the modes a person's files have, whatever the
// umask: directories 0755, files 0644.
func TestConvertWritesPlainModes(t *testing.T) {
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
	repo, _ := converted(t, t.TempDir(), "stack p a\nname x\n")
	for rel, want := range map[string]fs.FileMode{
		".game5":                    0o755,
		".game5/stack":              0o755,
		".game5/stack/members.game": 0o644,
		".game5/project.game":       0o644,
	} {
		info, err := os.Stat(filepath.Join(repo, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s is %v, want %v", rel, got, want)
		}
	}
}

// the anti-test: the modes are the ones asked for, not the umask's
// when it is wider.
func TestAntiConvertWritesPlainModes(t *testing.T) {
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	repo, _ := converted(t, t.TempDir(), "stack p a\n")
	info, err := os.Stat(filepath.Join(repo, ".game5", "stack"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("stack is %v under umask 077, want 0700", got)
	}
}

// a folder that cannot be made is said as that, not as the file in it
// that could not be opened after.
func TestConversionWriteSaysTheFolderThatFailed(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, ".game5", "testing"), "a file\n")
	err := config.Conversion{Files: []config.Made{
		{Path: ".game5/testing/x.game", Text: "x\n"}}}.Write(repo)
	if err == nil || !strings.HasPrefix(err.Error(), "mkdir") {
		t.Errorf("said %v, want a mkdir that failed", err)
	}
}

// the anti-test: with the folder free, the file is written.
func TestAntiConversionWriteSaysTheFolderThatFailed(t *testing.T) {
	repo := t.TempDir()
	err := config.Conversion{Files: []config.Made{
		{Path: ".game5/testing/x.game", Text: "x\n"}}}.Write(repo)
	if err != nil {
		t.Error(err)
	}
}

// a file that is there by the time it is written is ErrConverted, and is
// left as it was.
func TestConversionWriteLeavesAFileThatAppeared(t *testing.T) {
	repo := t.TempDir()
	where := filepath.Join(repo, ".game5", "testing", "x.game")
	put(t, where, "theirs\n")
	err := config.Conversion{Files: []config.Made{
		{Path: ".game5/testing/x.game", Text: "ours\n"}}}.Write(repo)
	raw, _ := os.ReadFile(where)
	if !errors.Is(err, config.ErrConverted) || string(raw) != "theirs\n" {
		t.Errorf("said %v, file is %q", err, raw)
	}
}

// the anti-test: a file that is not there is written, and is ours.
func TestAntiConversionWriteLeavesAFileThatAppeared(t *testing.T) {
	repo := t.TempDir()
	err := config.Conversion{Files: []config.Made{
		{Path: ".game5/testing/x.game", Text: "ours\n"}}}.Write(repo)
	raw, _ := os.ReadFile(filepath.Join(repo, ".game5", "testing", "x.game"))
	if err != nil || string(raw) != "ours\n" {
		t.Errorf("said %v, file is %q", err, raw)
	}
}

// a file that cannot be opened for another reason is said as that.
func TestConversionWriteSaysWhyAFileWillNotOpen(t *testing.T) {
	repo := t.TempDir()
	err := config.Conversion{Files: []config.Made{
		{Path: ".game5/" + strings.Repeat("x", 300) + ".game"}}}.Write(repo)
	if !errors.Is(err, syscall.ENAMETOOLONG) ||
		errors.Is(err, config.ErrConverted) {
		t.Errorf("said %v, want a name too long", err)
	}
}

// the anti-test: a name that fits opens.
func TestAntiConversionWriteSaysWhyAFileWillNotOpen(t *testing.T) {
	repo := t.TempDir()
	err := config.Conversion{Files: []config.Made{
		{Path: ".game5/" + strings.Repeat("x", 200) + ".game"}}}.Write(repo)
	if err != nil {
		t.Error(err)
	}
}

// a .game5 that is a link to a folder says something, even when the
// folder is empty: what is a link is never written over.
func TestConvertRefusesALinkedGame5(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, ".game"), "name x\n")
	if err := os.Mkdir(filepath.Join(repo, "elsewhere"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", filepath.Join(repo, ".game5")); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Convert(repo); !errors.Is(err, config.ErrConverted) {
		t.Errorf("said %v, want ErrConverted", err)
	}
}

// the anti-test: a .game5 that is an empty folder is converted into.
func TestAntiConvertRefusesALinkedGame5(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, ".game"), "name x\n")
	if err := os.Mkdir(filepath.Join(repo, ".game5"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Convert(repo); err != nil {
		t.Errorf("said %v", err)
	}
}
