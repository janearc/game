package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
)

// hookFixture is a clone prepared for release v1 to a dist, and the
// dotfile's lines for its project with these hooks said after it. out is
// a file a hook writes to.
func hookFixture(t *testing.T, hooks ...string) (one repo.Repo,
	lines []string, dist, out string) {
	t.Helper()
	one, _, _, dist = stickyFixture(t)
	out = filepath.Join(t.TempDir(), "hooked")
	lines = []string{"author ada", "var OUT " + out, "var DISTDIR " + dist,
		"var MARK varmark"}
	lines = append(lines, block("x", "", dist)...)
	lines = append(lines, hooks...)
	preparedAt(t, one, dist)
	return one, lines, dist, out
}

// slurp is a file's text, or nothing when it is not there.
func slurp(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// a release push to a local dist runs the hook after the push, in the
// repository's folder, with the dotfile's vars, the environment game has,
// and author, name, verb, release and dist, which the shell expands.
func TestAReleasePushRunsItsHookAfterThePush(t *testing.T) {
	t.Setenv("HOOK_PROBE", "seen")
	one, lines, dist, out := hookFixture(t,
		`hook release :: printf '%s|%s|%s|%s|%s|%s|%s|%s\n' "$author" `+
			`"$name" "$verb" "$release" "$dist" "$MARK" "$HOOK_PROBE" `+
			`"$(pwd -P)" >> "$OUT"; git -C "$DISTDIR" tag -l >> "$OUT"`)
	cfg := loadedAs(t, "x", lines, nil)
	driven, _ := consoleFor(false, "")
	err := releasePush(one, cfg, "v1", pushWays{}, driven, testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	here, err := filepath.EvalSymlinks(one.Dir())
	if err != nil {
		t.Fatal(err)
	}
	want := "ada|x|release|v1|" + dist + "|varmark|seen|" + here + "\nv1\n"
	if got := slurp(t, out); got != want {
		t.Errorf("the hook wrote\n%q\nwant\n%q", got, want)
	}
}

// several hooks for one verb run in the order they were written, and a
// hook for another verb does not run.
func TestHooksRunInOrderAndOnlyForTheirVerb(t *testing.T) {
	one, lines, _, out := hookFixture(t,
		`hook release :: echo first >> "$OUT"`,
		`hook push :: echo wrong >> "$OUT"`,
		`hook release :: echo second >> "$OUT"`)
	cfg := loadedAs(t, "x", lines, nil)
	driven, _ := consoleFor(false, "")
	err := releasePush(one, cfg, "v1", pushWays{}, driven, testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	if got := slurp(t, out); got != "first\nsecond\n" {
		t.Errorf("the hooks wrote %q, want first then second", got)
	}
}

// a hook that fails is said on stderr, with its exit code and where it
// was written; the verb still succeeds, and the hooks after it run.
func TestAFailingHookWarnsAndTheVerbSucceeds(t *testing.T) {
	one, lines, dist, out := hookFixture(t,
		`hook release :: echo oops >&2; exit 3`,
		`hook release :: echo after >> "$OUT"`)
	cfg := loadedAs(t, "x", lines, nil)
	driven, said := consoleFor(false, "")
	err := releasePush(one, cfg, "v1", pushWays{}, driven, testCommit,
		testBuilt)
	if err != nil {
		t.Fatalf("a failing hook failed the release: %v", err)
	}
	for _, phrase := range []string{"hook release", "exit code 3",
		"config:7"} {
		if !strings.Contains(said.String(), phrase) {
			t.Errorf("the warning %q does not say %q", said.String(),
				phrase)
		}
	}
	if !strings.Contains(refsOn(t, dist), "refs/tags/v1") {
		t.Errorf("the release did not land")
	}
	if got := slurp(t, out); got != "after\n" {
		t.Errorf("the hook after it wrote %q", got)
	}
}

// a hook's own output goes to game's stdout and stderr.
func TestAHooksOutputIsGamesOutput(t *testing.T) {
	one, lines, _, _ := hookFixture(t,
		`hook release :: echo to-out; echo to-err >&2`)
	cfg := loadedAs(t, "x", lines, nil)
	driven, said := consoleFor(false, "")
	var out bytes.Buffer
	err := releasePush(one, cfg, "v1", pushWays{}, into(driven, &out),
		testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "to-out\n") ||
		!strings.Contains(said.String(), "to-err\n") {
		t.Errorf("stdout %q, stderr %q", out.String(), said.String())
	}
}

// no hook runs when the verb fails: a release push of what was never
// prepared lands nothing and runs nothing.
func TestNoHookRunsWhenTheVerbFails(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	out := filepath.Join(t.TempDir(), "hooked")
	lines := []string{"author ada", "var OUT " + out}
	lines = append(lines, block("x", "", dist)...)
	lines = append(lines, `hook release :: echo ran >> "$OUT"`)
	cfg := loadedAs(t, "x", lines, nil)
	driven, _ := consoleFor(false, "")
	err := releasePush(one, cfg, "v1", pushWays{}, driven, testCommit,
		testBuilt)
	if err == nil {
		t.Fatal("a release that was never prepared was pushed")
	}
	if got := slurp(t, out); got != "" {
		t.Errorf("a hook ran after a failed release: %q", got)
	}
}

// a release prepared but not pushed is not a release: no hook runs.
func TestPreparingAReleaseRunsNoHook(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	out := filepath.Join(t.TempDir(), "hooked")
	lines := []string{"author ada", "var OUT " + out}
	lines = append(lines, block("x", "", dist)...)
	lines = append(lines, `hook release :: echo ran >> "$OUT"`)
	cfg := loadedAs(t, "x", lines, nil)
	driven, _ := consoleFor(false, "")
	err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, driven, testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	if got := slurp(t, out); got != "" {
		t.Errorf("preparing a release ran its hook: %q", got)
	}
}

// writeDotfile gives a dotfile these lines in a home of its own, and the
// home.
func writeDotfile(t *testing.T, lines []string) string {
	t.Helper()
	home := t.TempDir()
	at := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(at, runnable); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(at, "config"), []byte(text),
		fileMode); err != nil {
		t.Fatal(err)
	}
	return home
}

// through the real command path, a verb that succeeded runs its hook
// with the verb and project in the environment, and one that failed
// runs none.
func TestAHookRunsAfterAVerbThroughTheCommand(t *testing.T) {
	one, _, road, _ := stickyFixture(t)
	out := filepath.Join(t.TempDir(), "hooked")
	lines := []string{"author ada", "var OUT " + out}
	lines = append(lines, block("x", road, "")...)
	lines = append(lines, `hook push :: echo "$verb $name" >> "$OUT"`)
	home := writeDotfile(t, lines)
	if err := os.WriteFile(one.Path(".game"), []byte("name x\n"),
		fileMode); err != nil {
		t.Fatal(err)
	}
	code := playPzm([]string{"push"}, one.Dir(), home, home)
	if code != exitOK {
		t.Fatalf("push exited %d", code)
	}
	if got := slurp(t, out); got != "push x\n" {
		t.Errorf("the hook wrote %q, want %q", got, "push x\n")
	}
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "no-such-road.git")
	lines = []string{"var OUT " + out}
	lines = append(lines, block("x", gone, "")...)
	lines = append(lines, `hook push :: echo ran >> "$OUT"`)
	home = writeDotfile(t, lines)
	if code := playPzm([]string{"push"}, one.Dir(), home, home); code == exitOK {
		t.Error("a push to a road that is not there succeeded")
	}
	if got := slurp(t, out); got != "" {
		t.Errorf("a hook ran after a failed push: %q", got)
	}
}

// a hook for a word that is no verb is refused, by line, before the verb
// runs.
func TestAHookForNoVerbIsRefused(t *testing.T) {
	one, _, road, _ := stickyFixture(t)
	lines := block("x", road, "")
	lines = append(lines, "hook pushh :: true")
	home := writeDotfile(t, lines)
	if err := os.WriteFile(one.Path(".game"), []byte("name x\n"),
		fileMode); err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	code := runPzm([]string{"push"}, one.Dir(), home, home,
		strings.NewReader(""), io.Discard, &errs)
	if code == exitOK {
		t.Fatal("a hook for no verb was taken")
	}
	if !strings.Contains(errs.String(), "config:3: hook: pushh is no game verb") {
		t.Errorf("refused as %q", errs.String())
	}
}
