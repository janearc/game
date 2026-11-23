package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// staleProfile is a profile an earlier run left, naming a file no run of
// gateTree has.
const staleProfile = "mode: set\nexample.com/m/old/old.go:3.1,4.2 2 1\n"

// leaveStale writes the stale profile at each of the names under dir.
func leaveStale(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, goFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		err := os.WriteFile(filepath.Join(dir, name), []byte(staleProfile),
			0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
}

// a group that passed and wrote no profile is named even when an earlier
// run left one at its path: the old file is not this run's.
func TestAStaleGroupProfileIsNotThisRuns(t *testing.T) {
	t.Parallel()
	dir := gateTree(t)
	leaveStale(t, dir, goFolder+"/go-rapid.out")
	fake := rapidFake()
	delete(fake.profiles, "example.com/m/a")
	cfg := dotted(t, "rapid checks 2", "cover 10")
	err := check(repoAt(dir), cfg, fake.run, &bytes.Buffer{})
	if !errors.Is(err, os.ErrNotExist) || err == nil ||
		!strings.Contains(err.Error(), "wrote no profile") {
		t.Errorf("err %v, want the missing profile named", err)
	}
}

// the anti-test: when the groups do write, the merged profile is theirs
// and holds nothing of the stale ones, the merged one included.
func TestFreshGroupProfilesReplaceStaleOnes(t *testing.T) {
	t.Parallel()
	dir := gateTree(t)
	leaveStale(t, dir, goFolder+"/go-rapid.out", goFolder+"/go-plain.out",
		goProfile)
	cfg := dotted(t, "rapid checks 2", "cover 10")
	err := check(repoAt(dir), cfg, rapidFake().run, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	merged, err := os.ReadFile(filepath.Join(dir, goProfile))
	if err != nil || strings.Contains(string(merged), "old.go") ||
		!strings.Contains(string(merged), "a/x.go") {
		t.Errorf("merged %q, %v", merged, err)
	}
}

// a run whose tests fail leaves no merged profile, so a floor or report
// cannot be read from an earlier one.
func TestAFailedRunLeavesNoMergedProfile(t *testing.T) {
	t.Parallel()
	dir := gateTree(t)
	leaveStale(t, dir, goProfile)
	fake := rapidFake()
	fake.failing = map[string]string{"example.com/m/b": "FAIL\n"}
	cfg := dotted(t, "rapid checks 2", "cover 10")
	err := check(repoAt(dir), cfg, fake.run, &bytes.Buffer{})
	_, statErr := os.Stat(filepath.Join(dir, goProfile))
	if err == nil || !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("err %v, merged profile stat %v", err, statErr)
	}
}

// a profile path that cannot be removed is said, not skipped.
func TestClearProfilesSaysWhatItCannotRemove(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stuck := filepath.Join(dir, goProfile, "inside")
	if err := os.MkdirAll(stuck, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := clearProfiles(dir, nil); err == nil {
		t.Error("a non-empty directory at the profile's path was cleared")
	}
	if err := clearProfiles(t.TempDir(), nil); err != nil {
		t.Errorf("nothing to remove: %v", err)
	}
}

// a floor with a profile that names no file fails and says what to look
// at; it is not a pass for want of anything below the floor.
func TestAFloorWithNothingMeasuredFails(t *testing.T) {
	t.Parallel()
	dir := gateTree(t)
	cfg := dotted(t, "cover 50")
	err := gatedBy(t, dir, cfg, "mode: set\n", &bytes.Buffer{})
	if !errors.Is(err, errNothingMeasured) ||
		!strings.Contains(err.Error(), goProfile) {
		t.Errorf("empty profile under a floor: %v", err)
	}
}

// the anti-test: the same floor with a file measured is judged by it, and
// with no floor an empty profile is nothing to say.
func TestAFloorWithSomethingMeasuredIsJudged(t *testing.T) {
	t.Parallel()
	dir := gateTree(t)
	cfg := dotted(t, "cover 50")
	err := gatedBy(t, dir, cfg, gateProfile, &bytes.Buffer{})
	if err != nil {
		t.Errorf("measured, over the floor: %v", err)
	}
	none := dotted(t, "author x")
	err = gatedBy(t, dir, none, "mode: set\n", &bytes.Buffer{})
	if err != nil {
		t.Errorf("empty profile, no floor: %v", err)
	}
}

// an env call with no program word is an error in words, not an index
// past the slice.
func TestUnwrappedSaysAnEnvCallWithNoProgram(t *testing.T) {
	t.Parallel()
	_, _, err := unwrapped("env", []string{"A=1", "B=2"})
	if err == nil || !strings.Contains(err.Error(), "no program word") {
		t.Errorf("env with only settings: %v", err)
	}
	_, _, err = unwrapped("env", nil)
	if err == nil {
		t.Error("bare env was taken for a call")
	}
	fake := &goFake{}
	if _, err := fake.run(t.TempDir(), "env", "A=1"); err == nil {
		t.Error("the fake runner ran an env call with no program")
	}
}

// the anti-test: env with a program is unwrapped to it, and any other
// name is left as it is.
func TestUnwrappedFindsTheProgramPastTheSettings(t *testing.T) {
	t.Parallel()
	name, args, err := unwrapped("env", []string{"A=1", "go", "test", "x=y"})
	if err != nil || name != "go" || strings.Join(args, " ") != "test x=y" {
		t.Errorf("env: %q %q %v", name, args, err)
	}
	name, args, err = unwrapped("go", []string{"A=1"})
	if err != nil || name != "go" || len(args) != 1 {
		t.Errorf("not env: %q %q %v", name, args, err)
	}
}

// a verb run through the real command, on a repository with a warning in
// its .game5, says that warning on stderr once. run drives the process's
// own stderr, so this runs the test binary as game, as gameAs does.
func TestAVerbSaysTheRepositorysWarningOnStderrOnce(t *testing.T) {
	t.Parallel()
	work := freshTree(t, "x", map[string]string{
		".game5/a.game": "name x\ngame 0.5.0\nlint width 80\n",
	})
	_, errs, code := gameAs(t, work.Dir(), "0.5.0", "lint")
	want := filepath.Join(".game5", "a.game") + ":2: game is not said"
	if code != exitOK || strings.Count(errs, "game: warning: ") != 1 ||
		!strings.Contains(errs, want) {
		t.Errorf("exit %d, stderr %q, want one warning holding %q", code,
			errs, want)
	}
}

// the anti-test: the same line in .game is read, and nothing is said.
func TestAVerbSaysNoWarningForAReadFile(t *testing.T) {
	t.Parallel()
	work := freshTree(t, "x", map[string]string{
		".game": "lint width 80\nname x\ngame 0.5.0\n"})
	_, errs, code := gameAs(t, work.Dir(), "0.5.0", "lint")
	if code != exitOK || errs != "" {
		t.Errorf("exit %d, stderr %q, want none", code, errs)
	}
}
