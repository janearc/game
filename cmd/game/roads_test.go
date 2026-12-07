package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// the places of the first and second remote of a kind, as the block says
// them.
const (
	atFirst  = 0 // defined here: a list begins at nothing
	atSecond = 1 // defined here: one past the first
)

// consoleFor is the writer to hand a verb, with a console the test drives:
// it reads typed, it is a terminal or it is not, and what it says on
// stderr is the buffer given back. the verb's own output is discarded.
func consoleFor(tty bool, typed string) (speaking, *bytes.Buffer) {
	said := &bytes.Buffer{}
	driven := console{in: strings.NewReader(typed), errs: said, tty: tty}
	return speaking{out: io.Discard, con: driven}, said
}

// into is the same console with the verb's output going to out.
func into(driven speaking, out io.Writer) speaking {
	return speaking{out: out, con: driven.con}
}

// manyFixture is a clone with two roads and two dists, all bare
// repositories on this machine. the second road has main too.
func manyFixture(t *testing.T) (one repo.Repo, roads, dists []string) {
	t.Helper()
	one, _, road, dist := stickyFixture(t)
	dir := t.TempDir()
	second := filepath.Join(dir, "road2.git")
	other := filepath.Join(dir, "dist2.git")
	gitAt(t, dir, "init", "-q", "-b", "main", "--bare", second)
	gitAt(t, dir, "init", "-q", "-b", "main", "--bare", other)
	gitAt(t, one.Dir(), "push", "-q", second, "origin/main:refs/heads/main")
	return one, []string{road, second}, []string{dist, other}
}

// onlyFirst is the first of a list, alone.
func onlyFirst(list []string) []string { return list[:count.One] }

// manyConfig is the dotfile that names these roads and dists, in order,
// for the project x.
func manyConfig(t *testing.T, roads, dists []string) config.Config {
	t.Helper()
	lines := []string{"author ada", "project x"}
	for _, road := range roads {
		lines = append(lines, "\troad "+road)
	}
	for _, dist := range dists {
		lines = append(lines, "\tdist "+dist)
	}
	return loadedAs(t, "x", lines, nil)
}

// noChoice is what game says when a project has several of a kind and
// nothing chose.
func noChoice(word, env string, remotes []string) string {
	text := "x has several " + word + "s and game does not choose one " +
		"for you:\n"
	for place, remote := range remotes {
		text += "  " + strconv.Itoa(count.Next(place)) + " " + remote + "\n"
	}
	return text + "set " + env + " to one of them, by number or exactly " +
		"as written"
}

// refsOf is the branches a bare repository has, one to a line.
func refsOf(t *testing.T, bare string) string {
	t.Helper()
	return gitAt(t, bare, "for-each-ref", "--format=%(refname)",
		"refs/heads")
}

// refusedNoChoice fails the test unless the verb refused for want of a
// choice among the roads, in exactly the words.
func refusedNoChoice(t *testing.T, name string, err error, roads []string) {
	t.Helper()
	want := noChoice("road", "GAME_ROAD", roads)
	if err == nil || err.Error() != want {
		t.Errorf("%s: refused as\n%v\nwant\n%s", name, err, want)
	}
}

// with several roads and no choice, every verb that needs one refuses
// before it does anything, naming each road and GAME_ROAD.
func TestSeveralRoadsWithNoChoiceAreRefused(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, onlyFirst(dists))
	t.Setenv("GAME_ROAD", "")
	driven, _ := consoleFor(false, "")
	before := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	refusedNoChoice(t, "push", pushRoad(one, cfg, driven), roads)
	refusedNoChoice(t, "stick", stick(one, cfg, driven), roads)
	refusedNoChoice(t, "sticky", follow(one, cfg, driven), roads)
	refusedNoChoice(t, "unstick", unstick(one, cfg, driven), roads)
	if after := gitAt(t, one.Dir(), "rev-parse", "HEAD"); after != before {
		t.Errorf("a refused verb committed: %s -> %s", before, after)
	}
	for _, road := range roads {
		if refs := refsOf(t, road); strings.Contains(refs, "work") {
			t.Errorf("a refused verb pushed to %s", road)
		}
	}
}

// GAME_ROAD as a number chooses by the order the block says them, and the
// verb says which it used and that GAME_ROAD chose it.
func TestGameRoadByNumberChoosesTheRoad(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, onlyFirst(dists))
	t.Setenv("GAME_ROAD", "2")
	driven, said := consoleFor(false, "")
	if err := pushRoad(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refsOf(t, roads[atSecond]), "refs/heads/work") {
		t.Errorf("road 2 did not get the branch")
	}
	if strings.Contains(refsOf(t, roads[atFirst]), "work") {
		t.Errorf("road 1 got the branch, which was not chosen")
	}
	want := "road: GAME_ROAD chose 2, " + roads[atSecond] + "\n"
	if said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
}

// GAME_ROAD as the road exactly as written, after expansion, chooses it.
func TestGameRoadByNameChoosesTheRoad(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, onlyFirst(dists))
	t.Setenv("GAME_ROAD", roads[atFirst])
	driven, said := consoleFor(false, "")
	if err := pushRoad(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refsOf(t, roads[atFirst]), "refs/heads/work") {
		t.Errorf("road 1 did not get the branch")
	}
	if strings.Contains(refsOf(t, roads[atSecond]), "work") {
		t.Errorf("road 2 got the branch, which was not chosen")
	}
	want := "road: GAME_ROAD chose 1, " + roads[atFirst] + "\n"
	if said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
}

// a GAME_ROAD that is no road, or a number past the last, is refused and
// the refusal lists them.
func TestGameRoadThatMatchesNoneIsRefused(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, onlyFirst(dists))
	driven, _ := consoleFor(false, "")
	for _, given := range []string{"3", "0", "nope"} {
		t.Setenv("GAME_ROAD", given)
		err := pushRoad(one, cfg, driven)
		want := "GAME_ROAD=" + given + " matches none of the roads of x:\n" +
			"  1 " + roads[atFirst] + "\n  2 " + roads[atSecond]
		if err == nil || err.Error() != want {
			t.Errorf("GAME_ROAD=%s: refused as\n%v\nwant\n%s", given, err,
				want)
		}
	}
}

// with one road nothing changes: no GAME_ROAD is needed, nothing is said,
// and one that is set must still match it.
func TestOneRoadIsAsItWas(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, onlyFirst(roads), onlyFirst(dists))
	t.Setenv("GAME_ROAD", "")
	driven, said := consoleFor(false, "")
	if err := pushRoad(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if count.Positive(said.Len()) {
		t.Errorf("one road said %q on stderr", said.String())
	}
	t.Setenv("GAME_ROAD", "1")
	if err := pushRoad(one, cfg, driven); err != nil {
		t.Errorf("GAME_ROAD=1 refused for one road: %v", err)
	}
	t.Setenv("GAME_ROAD", roads[atSecond])
	err := pushRoad(one, cfg, driven)
	if err == nil || !strings.Contains(err.Error(), "matches none") {
		t.Errorf("a GAME_ROAD that is not the one road was taken: %v", err)
	}
}

// on a terminal game lists the roads numbered on stderr and reads a
// number from stdin.
func TestATerminalIsAskedWhichRoad(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, onlyFirst(dists))
	t.Setenv("GAME_ROAD", "")
	driven, said := consoleFor(true, "2\n")
	if err := pushRoad(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refsOf(t, roads[atSecond]), "refs/heads/work") {
		t.Errorf("road 2 did not get the branch")
	}
	want := "x has several roads; which one?\n  1 " + roads[atFirst] +
		"\n  2 " + roads[atSecond] + "\nroad number: road: you chose 2, " +
		roads[atSecond] + "\n"
	if said.String() != want {
		t.Errorf("said\n%q\nwant\n%q", said.String(), want)
	}
}

// an answer that is no number of a road is refused, and so is no answer.
func TestATerminalAnswerThatIsNoRoadIsRefused(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, onlyFirst(dists))
	t.Setenv("GAME_ROAD", "")
	driven, _ := consoleFor(true, "9\n")
	err := pushRoad(one, cfg, driven)
	if err == nil || !strings.Contains(err.Error(),
		`"9" is not a number from 1 to 2`) {
		t.Errorf("9 was taken: %v", err)
	}
	driven, _ = consoleFor(true, "two\n")
	err = pushRoad(one, cfg, driven)
	if err == nil || !strings.Contains(err.Error(),
		`"two" is not a number from 1 to 2`) {
		t.Errorf("two was taken: %v", err)
	}
	driven, _ = consoleFor(true, "")
	err = pushRoad(one, cfg, driven)
	if err == nil || err.Error() != noChoice("road", "GAME_ROAD", roads) {
		t.Errorf("no answer was taken: %v", err)
	}
	for _, road := range roads {
		if strings.Contains(refsOf(t, road), "work") {
			t.Errorf("a refused answer pushed to %s", road)
		}
	}
}

// a build that syncs a claimed tree reaches for the road too, and does
// not choose one.
func TestSyncBuildDoesNotChooseARoad(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, onlyFirst(dists))
	t.Setenv("GAME_ROAD", "")
	driven, _ := consoleFor(false, "")
	_, err := syncBuild(one, cfg, driven)
	if err == nil || err.Error() != noChoice("road", "GAME_ROAD", roads) {
		t.Errorf("sync build refused as %v", err)
	}
}

// push guards a dist, so with several dists it needs one too.
func TestPushWithSeveralDistsNeedsOne(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, onlyFirst(roads), dists)
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "")
	driven, _ := consoleFor(false, "")
	err := pushRoad(one, cfg, driven)
	if err == nil || err.Error() != noChoice("dist", "GAME_DIST", dists) {
		t.Errorf("push refused as %v", err)
	}
	if strings.Contains(refsOf(t, roads[atFirst]), "work") {
		t.Errorf("a refused push reached the road")
	}
}

// history asks the dist, so with several it refuses to guess.
func TestHistoryWithSeveralDistsNeedsOne(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, onlyFirst(roads), dists)
	t.Setenv("GAME_DIST", "")
	driven, _ := consoleFor(false, "")
	err := who(one, cfg, driven)
	if err == nil || err.Error() != noChoice("dist", "GAME_DIST", dists) {
		t.Errorf("history refused as %v", err)
	}
	t.Setenv("GAME_DIST", "2")
	var out bytes.Buffer
	if err := who(one, cfg, into(driven, &out)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "nothing on "+dists[atSecond]+" yet") {
		t.Errorf("history did not ask dist 2: %s", out.String())
	}
}

// release push goes to the one dist chosen, never to all, and refuses
// before it pushes anything when none is chosen.
func TestReleasePushGoesToTheChosenDistOnly(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, onlyFirst(roads), dists)
	driven, _ := consoleFor(false, "")
	t.Setenv("GAME_DIST", "2")
	err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, driven, testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GAME_DIST", "")
	err = releasePush(one, cfg, "v1", pushWays{}, driven, testCommit,
		testBuilt)
	if err == nil || err.Error() != noChoice("dist", "GAME_DIST", dists) {
		t.Fatalf("release push refused as %v", err)
	}
	if refsOn(t, dists[atFirst]) != "" || refsOn(t, dists[atSecond]) != "" {
		t.Errorf("a refused release push reached a dist")
	}
	t.Setenv("GAME_DIST", dists[atSecond])
	err = releasePush(one, cfg, "v1", pushWays{}, driven, testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	if refsOn(t, dists[atFirst]) != "" ||
		!strings.Contains(refsOn(t, dists[atSecond]), "refs/tags/v1") {
		t.Errorf("dist 1 has %q, dist 2 has %q", refsOn(t, dists[atFirst]),
			refsOn(t, dists[atSecond]))
	}
}

// release diff takes the dist too.
func TestReleaseDiffWithSeveralDistsNeedsOne(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, onlyFirst(roads), dists)
	t.Setenv("GAME_DIST", "")
	driven, _ := consoleFor(false, "")
	err := releaseDiff(one, cfg, "v1", neverWords(), driven)
	if err == nil || err.Error() != noChoice("dist", "GAME_DIST", dists) {
		t.Errorf("release diff refused as %v", err)
	}
}

// oneClone is a clone to hold a stack, and no more.
func oneClone(t *testing.T) repo.Repo {
	t.Helper()
	one, _, _, _ := stickyFixture(t)
	return one
}

// a stack member whose block has several dists, or several roads, is
// refused by every verb that finds a member's remote, naming them.
func TestAStackMemberWithSeveralRemotesIsRefused(t *testing.T) {
	dotfile := []string{"project m", "\tdist /d/one.git", "\tdist /d/two.git",
		"\troad /r/one.git", "project n", "\tdist /d/n.git"}
	cfg := loadedAs(t, "x", dotfile, []string{"stack m main", "stack n main"})
	_, err := remotesFrom(cfg, "dist")
	want := "stack member m has several dists in " + cfg.Dotfile() +
		": 1 /d/one.git, 2 /d/two.git; a member has one place to come " +
		"from, so nothing here picks one for it, a default included"
	if err == nil || err.Error() != want {
		t.Errorf("remotes from dist: %v, want %s", err, want)
	}
	if _, err := remotesFrom(cfg, "road"); err != nil {
		t.Errorf("m has one road, and remotes from road said %v", err)
	}
	asked := stackAsk{from: "dist", parallel: count.One}
	err = buildStack(oneClone(t), cfg, asked, io.Discard, nil)
	if err == nil || err.Error() != want {
		t.Errorf("build stack: %v, want %s", err, want)
	}
}

// trees lists every road and every dist, numbered when there are several,
// and puts its guard on the dist chosen.
func TestTreesListsEveryRoadAndDistNumbered(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, onlyFirst(dists))
	t.Setenv("GAME_DIST", "")
	var out bytes.Buffer
	if err := trees(one, cfg, &out); err != nil {
		t.Fatal(err)
	}
	want := "road 1: " + roads[atFirst] + "\nroad 2: " + roads[atSecond] +
		"\ndist: " + dists[atFirst] + "\n"
	if !strings.HasPrefix(out.String(), want) {
		t.Errorf("trees said\n%s\nwant it to start\n%s", out.String(), want)
	}
	cfg = manyConfig(t, onlyFirst(roads), dists)
	out.Reset()
	err := trees(one, cfg, &out)
	want = "road: " + roads[atFirst] + "\ndist 1: " + dists[atFirst] +
		"\ndist 2: " + dists[atSecond] + "\n"
	if !strings.HasPrefix(out.String(), want) {
		t.Errorf("trees said\n%s\nwant it to start\n%s", out.String(), want)
	}
	if err != nil {
		t.Errorf("trees refused with no dist chosen: %v", err)
	}
	if !strings.HasSuffix(out.String(), "guard: it goes on one dist and "+
		"there are several; set GAME_DIST to choose it\n") {
		t.Errorf("trees did not say how to choose: %s", out.String())
	}
	t.Setenv("GAME_DIST", "1")
	if err := trees(one, cfg, io.Discard); err != nil {
		t.Errorf("trees with GAME_DIST set: %v", err)
	}
	hooks := gitAt(t, one.Dir(), "config", "core.hooksPath")
	guard, err := os.ReadFile(filepath.Join(hooks, "pre-push"))
	if err != nil || !strings.Contains(string(guard), dists[atFirst]) {
		t.Errorf("the guard is not on the chosen dist: %v", err)
	}
}

// stick commits the claim, so it resolves the road and the dist before
// it commits anything: one road and two dists with no choice is refused
// with the tree as it was.
func TestStickWithSeveralDistsRefusesBeforeItCommits(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, onlyFirst(roads), dists)
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "")
	driven, _ := consoleFor(false, "")
	before := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	err := stick(one, cfg, driven)
	if err == nil || err.Error() != noChoice("dist", "GAME_DIST", dists) {
		t.Errorf("stick refused as %v", err)
	}
	if after := gitAt(t, one.Dir(), "rev-parse", "HEAD"); after != before {
		t.Errorf("a refused stick committed: %s -> %s", before, after)
	}
	if _, err := os.Stat(one.Path(".sticky")); err == nil {
		t.Errorf("a refused stick left a claim")
	}
}

// unstick is the same: the claim stays, and so does HEAD, when the dist
// is not chosen.
func TestUnstickWithSeveralDistsRefusesBeforeItCommits(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, onlyFirst(roads), dists)
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "1")
	driven, _ := consoleFor(false, "")
	if err := stick(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GAME_DIST", "")
	before := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	claim := slurp(t, one.Path(".sticky"))
	err := unstick(one, cfg, driven)
	if err == nil || err.Error() != noChoice("dist", "GAME_DIST", dists) {
		t.Errorf("unstick refused as %v", err)
	}
	if after := gitAt(t, one.Dir(), "rev-parse", "HEAD"); after != before {
		t.Errorf("a refused unstick committed: %s -> %s", before, after)
	}
	if slurp(t, one.Path(".sticky")) != claim {
		t.Errorf("a refused unstick changed the claim")
	}
}

// stick asks at most once: the terminal is read for the road and for the
// dist once each, and the push uses both.
func TestStickAsksEachChoiceOnce(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, roads, dists)
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "")
	driven, said := consoleFor(true, "2\n1\n")
	if err := stick(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if strings.Count(said.String(), "road number: ") != count.One ||
		strings.Count(said.String(), "dist number: ") != count.One {
		t.Errorf("stick asked more than once:\n%s", said.String())
	}
	if !strings.Contains(refsOf(t, roads[atSecond]), "refs/heads/work") {
		t.Errorf("the claim did not reach road 2")
	}
}

// trees is a look and never refuses: a GAME_DIST or GAME_ROAD that
// matches none is said on the guard line, and the exit is clean.
func TestTreesSaysABadChoiceAndDoesNotRefuse(t *testing.T) {
	one, roads, dists := manyFixture(t)
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "nope")
	var out bytes.Buffer
	cfg := manyConfig(t, onlyFirst(roads), dists)
	if err := trees(one, cfg, &out); err != nil {
		t.Errorf("trees refused a bad GAME_DIST: %v", err)
	}
	if !strings.Contains(out.String(), "guard: GAME_DIST=nope matches none") {
		t.Errorf("trees said\n%s", out.String())
	}
	out.Reset()
	cfg = manyConfig(t, onlyFirst(roads), onlyFirst(dists))
	if err := trees(one, cfg, &out); err != nil {
		t.Errorf("trees refused a GAME_DIST that is not the one: %v", err)
	}
	if !strings.Contains(out.String(), "guard: GAME_DIST=nope matches none") {
		t.Errorf("trees said\n%s", out.String())
	}
	t.Setenv("GAME_DIST", "")
	t.Setenv("GAME_ROAD", "nope")
	out.Reset()
	if err := trees(one, cfg, &out); err != nil {
		t.Errorf("trees refused a bad GAME_ROAD: %v", err)
	}
	if !strings.Contains(out.String(), "guard: GAME_ROAD=nope matches none") {
		t.Errorf("trees said\n%s", out.String())
	}
}

// a GAME_DIST that is not the project's one dist stops the verb, as
// GAME_ROAD does: a remote you named that is not this project's is not
// ignored.
func TestGameDistThatIsNotTheOneDistIsRefused(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := manyConfig(t, onlyFirst(roads), onlyFirst(dists))
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", dists[atSecond])
	driven, _ := consoleFor(false, "")
	err := pushRoad(one, cfg, driven)
	if err == nil || !strings.Contains(err.Error(), "matches none") {
		t.Errorf("a GAME_DIST that is not the dist was taken: %v", err)
	}
}

// trees shows the refusal a member would meet where it would be placed.
func TestTreesSaysWhyAMemberHasNoPlace(t *testing.T) {
	dotfile := []string{"project m", "\tdist /d/one.git", "\tdist /d/two.git"}
	cfg := loadedAs(t, "x", dotfile, []string{"stack m main"})
	var out bytes.Buffer
	if err := trees(oneClone(t), cfg, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\tdist: stack member m has "+
		"several dists") {
		t.Errorf("trees said\n%s", out.String())
	}
}
