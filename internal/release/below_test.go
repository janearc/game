package release_test

import (
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/release"
	"github.com/janearc/game/internal/repo"
)

// belowRepo is a repository of one commit holding the files given.
func belowRepo(t *testing.T, files map[string]string) repo.Repo {
	t.Helper()
	dir := t.TempDir()
	gitRepo(t, dir, files)
	return repoAt(dir)
}

// searched is a repository with a folder whose .game says the lines
// given, and a top .game that says only its name.
func searched(t *testing.T, lines string) repo.Repo {
	t.Helper()
	return belowRepo(t, map[string]string{
		".game":               "name x\n",
		"sub/.game":           lines,
		"sub/reports/note.md": "a note\n",
		"sub/README.md":       "read me\n",
	})
}

// plain is a release that omits, excludes and allows nothing.
func plain() release.Options { return release.For("x", "", "v1") }

// unreadOf is what Below finds, or the test's end.
func unreadOf(t *testing.T, work repo.Repo,
	asked release.Options) []release.Unread {
	t.Helper()
	unread, err := release.Below(work, asked)
	if err != nil {
		t.Fatal(err)
	}
	return unread
}

// the bug: an omit in a .game below the top is named, with the file that
// says it and the line the top's .game would say.
func TestBelowNamesAnOmitTheTopDoesNotSay(t *testing.T) {
	t.Parallel()
	work := searched(t, "omit reports\n")
	unread := unreadOf(t, work, plain())
	if len(unread) != count.One {
		t.Fatalf("unread: %v, want the one omit", unread)
	}
	line := unread[count.Nothing]
	want := "sub/.game: omit reports: a release reads only the top's " +
		".game and .game5; say there: omit sub/reports"
	if line.File() != "sub/.game" || line.String() != want {
		t.Fatalf("got %q in %q, want %q", line, line.File(), want)
	}
}

// an omit the top says of the same path, of a folder above it, or with
// a slash after it, is covered: nothing is unread.
func TestBelowPassesAnOmitTheTopCovers(t *testing.T) {
	t.Parallel()
	work := searched(t, "omit reports\n")
	for _, top := range []string{"sub/reports", "sub", "sub/reports/",
		"./sub/reports"} {
		asked := plain().Omitting([]string{"other", top})
		if unread := unreadOf(t, work, asked); !count.None(len(unread)) {
			t.Errorf("omit %s at the top left %v unread", top, unread)
		}
	}
}

// the anti-test: a top omit of another path is no cover, though it
// begins with the same letters or is a file under the folder.
func TestBelowIsNotCoveredByAnotherPath(t *testing.T) {
	t.Parallel()
	work := searched(t, "omit reports\n")
	for _, top := range []string{"sub/rep", "sub/reports/note.md",
		"reports", "sub/reports-old"} {
		asked := plain().Omitting([]string{top})
		if unread := unreadOf(t, work, asked); len(unread) != count.One {
			t.Errorf("omit %s at the top covered the omit: %v", top, unread)
		}
	}
}

// an exclude below the top is named unless a prefix the top's sweep
// leaves alone holds the path.
func TestBelowNamesAnExcludeTheTopDoesNotSay(t *testing.T) {
	t.Parallel()
	work := searched(t, "exclude reports\n")
	unread := unreadOf(t, work, plain())
	want := "sub/.game: exclude reports: a release reads only the top's " +
		".game and .game5; say there: exclude sub/reports"
	if len(unread) != count.One || unread[count.Nothing].String() != want {
		t.Fatalf("unread: %v, want %q", unread, want)
	}
	for _, top := range []string{"sub/reports", "sub/", "sub/reports/",
		"sub/rep"} {
		asked := plain().Swept(sworn, []string{top}, nil)
		if unread := unreadOf(t, work, asked); !count.None(len(unread)) {
			t.Errorf("exclude %s at the top left %v unread", top, unread)
		}
	}
	other := plain().Swept(sworn, []string{"reports", "sub/reports/a"}, nil)
	if unread := unreadOf(t, work, other); len(unread) != count.One {
		t.Errorf("another prefix covered the exclude: %v", unread)
	}
}

// a sweep allowance below the top is named by the kinds the top does not
// allow the same file, and by none when the top allows them all.
func TestBelowNamesTheKindsTheTopDoesNotAllow(t *testing.T) {
	t.Parallel()
	work := searched(t, "sweep allow README.md emails author\n")
	some := map[string][]string{"sub/README.md": {"emails"},
		"README.md": {"emails", "author"}}
	unread := unreadOf(t, work, plain().Swept(sworn, nil, some))
	want := "sub/.game: sweep allow README.md author: a release reads " +
		"only the top's .game and .game5; say there: " +
		"sweep allow sub/README.md author"
	if len(unread) != count.One || unread[count.Nothing].String() != want {
		t.Fatalf("unread: %v, want %q", unread, want)
	}
	all := map[string][]string{"sub/README.md": {"author", "emails"}}
	covered := unreadOf(t, work, plain().Swept(sworn, nil, all))
	if !count.None(len(covered)) {
		t.Errorf("the top allows both kinds, and %v is unread", covered)
	}
}

// every line is named, in the order HEAD lists the files and each file
// says its lines: omit, then exclude, then sweep allow.
func TestBelowNamesEveryLineInOrder(t *testing.T) {
	t.Parallel()
	work := belowRepo(t, map[string]string{
		".game":     "name x\n",
		"b/.game":   "exclude data\nomit data\n",
		"a/c/.game": "sweep allow notes.md emails\nomit drafts\n",
	})
	var got []string
	for _, line := range unreadOf(t, work, plain()) {
		got = append(got, line.File()+" wants "+
			strings.SplitAfter(line.String(), "say there: ")[count.One])
	}
	want := []string{"a/c/.game wants omit a/c/drafts",
		"a/c/.game wants sweep allow a/c/notes.md emails",
		"b/.game wants omit b/data", "b/.game wants exclude b/data"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"),
			strings.Join(want, "\n"))
	}
}

// the anti-test: what is not a .game below the top says nothing. the
// top's own .game, a file whose name only ends .game, a .game with no
// such line, and a .game on disk that HEAD does not hold.
func TestBelowReadsOnlyAGameFileHeadHoldsBelowTheTop(t *testing.T) {
	t.Parallel()
	work := belowRepo(t, map[string]string{
		".game":                      "name x\nomit drafts\n",
		"sub/notes.game":             "omit reports\n",
		".game5/omissions/docs.game": "doc/drafts\n",
		"runs/.game":                 "run hello . :: echo hello\n",
		".gitignore":                 "bin/\n",
		"bin/stack/member/.game":     "name member\nomit private\n",
	})
	if unread := unreadOf(t, work, plain()); !count.None(len(unread)) {
		t.Fatalf("unread: %v, want none", unread)
	}
}

// a .game below the top that game cannot read is the error, by its
// path, and nothing is called unread.
func TestBelowRefusesAGameFileItCannotRead(t *testing.T) {
	t.Parallel()
	work := searched(t, "sweep deny README.md\n")
	unread, err := release.Below(work, plain())
	if err == nil || unread != nil ||
		!strings.Contains(err.Error(), "sub/.game") ||
		!strings.Contains(err.Error(), "below the top") {
		t.Fatalf("a .game that does not read: %v, %v", unread, err)
	}
}

// a git that cannot list HEAD, or cannot show a .game it listed, is
// the error: a release does not go on as if nothing were below.
func TestBelowRefusesWhenGitCannotListOrShow(t *testing.T) {
	work := searched(t, "omit reports\n")
	for _, condition := range []string{"[ \"$1\" = ls-tree ]",
		"[ \"$1\" = show ]"} {
		t.Run(condition, func(t *testing.T) {
			releaseGitFailure(t, condition)
			unread, err := release.Below(work, plain())
			if err == nil || unread != nil || !strings.Contains(
				err.Error(), "release boundary refused") {
				t.Fatalf("git refused: %v, %v", unread, err)
			}
		})
	}
}

// a .game in a folder the top omits is not read, whatever it says and
// though game could not read it: nothing beside it ships.
func TestBelowPassesAGameFileInAnOmittedFolder(t *testing.T) {
	t.Parallel()
	work := belowRepo(t, map[string]string{
		".game":          "name x\n",
		"sub/.game":      "exclude data\nsweep allow README.md emails\n",
		"sub/deep/.game": "sweep deny README.md\n",
	})
	for _, top := range []string{"sub", "."} {
		asked := plain().Omitting([]string{top})
		unread, err := release.Below(work, asked)
		if err != nil || !count.None(len(unread)) {
			t.Errorf("omit %s at the top: %v, %v", top, unread, err)
		}
	}
}

// the anti-test: the top omitting the .game itself, and not its folder,
// leaves the folder shipping, so its lines are still named.
func TestBelowReadsAGameFileWhoseFolderShips(t *testing.T) {
	t.Parallel()
	work := searched(t, "omit reports\n")
	asked := plain().Omitting([]string{"sub/.game"})
	if unread := unreadOf(t, work, asked); len(unread) != count.One {
		t.Fatalf("unread: %v, want the one omit", unread)
	}
}

// an exclude or an allowance of a path the release leaves out is
// covered, since its sweep never reads the path; one of a path that
// ships is not.
func TestBelowPassesWhatTheReleaseLeavesOut(t *testing.T) {
	t.Parallel()
	work := searched(t, "exclude reports\n"+
		"sweep allow reports/note.md emails\n")
	left := plain().Omitting([]string{"sub/reports"})
	if unread := unreadOf(t, work, left); !count.None(len(unread)) {
		t.Errorf("the top omits the folder, and %v is unread", unread)
	}
	swept := plain().Omitting([]string{"sub/drafts"})
	both := count.Next(count.One)
	if unread := unreadOf(t, work, swept); len(unread) != both {
		t.Errorf("another folder omitted: %v, want both lines", unread)
	}
}

// a name that begins with a space is first in HEAD's listing, and is
// read with its space.
func TestBelowKeepsTheSpaceThatBeginsAName(t *testing.T) {
	t.Parallel()
	work := belowRepo(t, map[string]string{
		".game":    "name x\n",
		" d/.game": "omit drafts\n",
	})
	unread := unreadOf(t, work, plain())
	if len(unread) != count.One ||
		unread[count.Nothing].File() != " d/.game" {
		t.Fatalf("unread: %v, want the omit in \" d/.game\"", unread)
	}
}

// a .game below the top that says what such a file is for, and none
// of what a release would not read, is read without complaint.
func TestBelowReadsTheLinesAFolderIsFor(t *testing.T) {
	t.Parallel()
	work := searched(t, "name sub\ngame 0.5.0\n"+
		"run hello . :: echo hello\ntarget made . :: true\n"+
		"needs TOKEN a test\nlint width 80\nrapid checks 10\n")
	if unread := unreadOf(t, work, plain()); !count.None(len(unread)) {
		t.Fatalf("unread: %v, want none", unread)
	}
}

// an allowance below the top of a file the top's sweep leaves alone is
// covered by that exclude, with nothing omitted.
func TestBelowPassesAnAllowanceOfAFileTheTopExcludes(t *testing.T) {
	t.Parallel()
	work := searched(t, "sweep allow README.md emails\n")
	spared := plain().Swept(sworn, []string{"sub/README.md"}, nil)
	if unread := unreadOf(t, work, spared); !count.None(len(unread)) {
		t.Errorf("the top excludes the file, and %v is unread", unread)
	}
	other := plain().Swept(sworn, []string{"sub/notes.md"}, nil)
	if unread := unreadOf(t, work, other); len(unread) != count.One {
		t.Errorf("another file excluded: %v, want the allowance", unread)
	}
}
