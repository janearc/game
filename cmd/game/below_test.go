package main

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
)

// belowFiles is a folder with a .game of its own that omits and
// excludes its reports, and a report.
var belowFiles = map[string]string{
	"sub/.game":           "omit reports\nexclude reports\n",
	"sub/reports/note.md": "a note\n",
}

// setSaidBelow commits a .game below the top that omits and excludes a
// folder the top's .game says nothing of.
func setSaidBelow(t *testing.T, clone repo.Repo, _ *gateSpec) {
	commitFiles(t, clone.Dir(), belowFiles)
}

// setUnreadBelow commits a .game below the top that game cannot read.
func setUnreadBelow(t *testing.T, clone repo.Repo, _ *gateSpec) {
	commitFiles(t, clone.Dir(), map[string]string{
		"sub/.game": "sweep deny README.md\n"})
}

// a release says each line below the top that it would not read, with
// the line to say at the top, and prepares nothing.
func TestAReleaseSaysEachLineBelowTheTop(t *testing.T) {
	t.Parallel()
	one, _, road, dist := stickyFixture(t)
	setSaidBelow(t, one, nil)
	var said bytes.Buffer
	err := releasePrepare(one, cfgFor(t, "ada", road, dist), "v1", releaseCheckAsk{},
		&said, testCommit, testBuilt)
	if !refused(err, "refused: 2 said below the top") {
		t.Fatalf("%v, want both lines refused", err)
	}
	want := "refused: sub/.game: omit reports: a release reads only the " +
		"top's .game and .game5; say there: omit sub/reports\n" +
		"refused: sub/.game: exclude reports: a release reads only the " +
		"top's .game and .game5; say there: exclude sub/reports\n"
	if said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
}

// with both lines said at the top the release is prepared, and the
// folder is left out of it.
func TestAReleaseGoesOnWhenTheTopSaysWhatIsBelow(t *testing.T) {
	t.Parallel()
	one, _, road, dist := stickyFixture(t)
	setSaidBelow(t, one, nil)
	cfg := cfgWith(t, "ada", road, dist, "omit sub/reports",
		"exclude sub/reports")
	if err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, io.Discard,
		testCommit, testBuilt); err != nil {
		t.Fatal(err)
	}
	held, err := one.Git("ls-tree", "-r", "--name-only", refOf("v1"))
	if err != nil || strings.Contains(held, "sub/reports") ||
		!strings.Contains(held, "sub/.game") {
		t.Errorf("the release holds %q, %v", held, err)
	}
}

// the anti-test: the top excluding the folder is not the top omitting
// it. the omit is still refused, alone, and the folder would ship.
func TestAReleaseRefusesTheOmitTheTopOnlyExcludes(t *testing.T) {
	t.Parallel()
	one, _, road, dist := stickyFixture(t)
	setSaidBelow(t, one, nil)
	var said bytes.Buffer
	cfg := cfgWith(t, "ada", road, dist, "exclude sub/reports")
	err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, &said, testCommit,
		testBuilt)
	if !refused(err, "refused: 1 said below the top") ||
		strings.Contains(said.String(), "exclude reports") ||
		!strings.Contains(said.String(), "sub/.game: omit reports") {
		t.Errorf("%v, having said %q", err, said.String())
	}
}

// the top omitting the folder covers the exclude below as well: a
// release's sweep never reads what the release leaves out.
func TestAReleaseGoesOnWhenTheTopOmitsWhatIsExcludedBelow(t *testing.T) {
	t.Parallel()
	one, _, road, dist := stickyFixture(t)
	setSaidBelow(t, one, nil)
	cfg := cfgWith(t, "ada", road, dist, "omit sub/reports")
	if err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, io.Discard,
		testCommit, testBuilt); err != nil {
		t.Fatal(err)
	}
}

// release diff says each line below the top as one a release would
// refuse, before the diff, and goes on to show the diff.
func TestReleaseDiffSaysWhatIsBelowTheTop(t *testing.T) {
	t.Parallel()
	one, _, road, dist := stickyFixture(t)
	setSaidBelow(t, one, nil)
	var out bytes.Buffer
	err := releaseDiff(one, cfgFor(t, "ada", road, dist), "v1", words(t),
		&out)
	if err != nil {
		t.Fatal(err)
	}
	first := "would be refused: sub/.game: omit reports: a release " +
		"reads only the top's .game and .game5; say there: omit sub/reports\n" +
		"would be refused: sub/.game: exclude reports: "
	if !strings.HasPrefix(out.String(), first) ||
		!strings.Contains(out.String(), "\nrelease diff x v1: ") {
		t.Errorf("said %q", out.String())
	}
}

// a .game below the top that game cannot read stops a diff, by the
// file's path, as it stops a release.
func TestReleaseDiffRefusesAGameFileBelowItCannotRead(t *testing.T) {
	t.Parallel()
	one, _, road, dist := stickyFixture(t)
	setUnreadBelow(t, one, nil)
	err := releaseDiff(one, cfgFor(t, "ada", road, dist), "v1", words(t),
		io.Discard)
	if !refused(err, "a .game below the top: sub/.game") {
		t.Errorf("%v, want the file named", err)
	}
}

// release stack holds its root to the same: a .game below the top of
// the root that says what the top does not is refused before anything
// is assembled, and no stack is kept.
func TestReleaseStackRefusesWhatIsSaidBelowTheTop(t *testing.T) {
	t.Parallel()
	own, _, _, cfg := stackFixture(t)
	commitFiles(t, own.Dir(), belowFiles)
	var out bytes.Buffer
	err := releaseStack(own, cfg, "v1", "dist", releaseCheckAsk{}, &out, testCommit,
		testBuilt)
	if !refused(err, "refused: 2 said below the top") ||
		!strings.Contains(out.String(), "refused: sub/.game: omit reports") {
		t.Fatalf("%v, having said %q", err, out.String())
	}
	if kept, _ := own.Git("rev-parse", "--verify", "-q",
		refOf("v1")); kept != "" {
		t.Errorf("a refused stack kept %q", kept)
	}
}

// the anti-test: a stack whose root's .game omits the folder goes on.
// the root's own lines reach the check, and the stack is kept.
func TestReleaseStackGoesOnWhenTheRootSaysWhatIsBelow(t *testing.T) {
	t.Parallel()
	own, dist, member, _ := stackFixture(t)
	commitFiles(t, own.Dir(), belowFiles)
	projects := slices.Concat(block("s", "", dist),
		block("a", "", member.Dir()))
	cfg := loadedAs(t, "s", projects,
		[]string{"stack a main", "omit sub/reports"})
	if err := releaseStack(own, cfg, "v1", "dist", releaseCheckAsk{}, io.Discard,
		testCommit, testBuilt); err != nil {
		t.Fatal(err)
	}
	if kept, _ := own.Git("rev-parse", "--verify", "-q",
		refOf("v1")); kept == "" {
		t.Error("no ref for the prepared stack")
	}
}
