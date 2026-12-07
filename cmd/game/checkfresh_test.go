package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fresh and cached are the go test lines the stand-in asks for, in the
// folder root: with -count=1, and as go's cache may answer.
const (
	freshTests  = "root: go test -count=1 ./..."
	cachedTests = "root: go test ./..."
)

// the go test lines of a release, which measures as check --cover does.
const (
	freshMeasuredTests = "root: go test -count=1 -coverprofile=" +
		goFolder + "/go-plain.out ./..."
	cachedMeasuredTests = "root: go test -coverprofile=" + goFolder +
		"/go-plain.out ./..."
)

// check lets go's cache answer, and release lets it answer with the words
// of check --cover, so a check that passed leaves the release's tests
// cached. --fresh and verify use -count=1.
func TestReleaseUsesTheSameCacheAsCheckByDefault(t *testing.T) {
	t.Parallel()
	module := map[string]string{"go.mod": "module x\n"}
	work := cleaned(t, "root", module)
	everyday := &asked{}
	if err := check(work, blankConfig(), everyday.run,
		&bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(everyday.said, cachedTests) ||
		slices.Contains(everyday.said, freshTests) {
		t.Errorf("check asked %q", everyday.said)
	}
	for _, fresh := range []bool{false, true} {
		released := &asked{}
		err := releaseChecks(work, blankConfig(), releaseCheckAsk{fresh: fresh},
			released.run, &bytes.Buffer{})
		hasCached := slices.Contains(released.said, cachedMeasuredTests)
		hasFresh := slices.Contains(released.said, freshMeasuredTests)
		if err != nil || hasFresh != fresh || hasCached == fresh {
			t.Errorf("release checks, fresh %t: %v, asked %q", fresh, err, released.said)
		}
	}
	// verify measures what it runs, to tell the coverage, so the stand-in
	// is one that writes the profile it is asked for
	verified := &goFake{profiles: map[string]string{"./...": plainProfile}}
	err := verifyWith(work, blankConfig(), verified.run, &bytes.Buffer{})
	if err != nil || !slices.Contains(verified.calls, freshMeasured) ||
		slices.ContainsFunc(verified.calls, cachedGoTest) {
		t.Errorf("verify: %v, asked %q", err, verified.calls)
	}
}

// a check is measured when it is asked to be, for a caller that reads the
// profile, though it has no floor and no report; one not asked is not.
func TestAMeasureAskedForGivesTheTestsAProfile(t *testing.T) {
	t.Parallel()
	for measure, want := range map[bool]bool{true: true, false: false} {
		fake := &goFake{profiles: map[string]string{"./...": plainProfile}}
		work := cleaned(t, "root", map[string]string{"go.mod": "module x\n"})
		err := checkWith(work, blankConfig(), fake.run, &bytes.Buffer{},
			coverAsk{measure: measure})
		measured := slices.ContainsFunc(fake.calls, func(call string) bool {
			return strings.Contains(call, "-coverprofile=")
		})
		_, found := os.Stat(filepath.Join(work.Dir(), goProfile))
		if err != nil || measured != want || (found == nil) != want {
			t.Errorf("measure %v: %v, measured %v, profile %v, calls %q",
				measure, err, measured, found, fake.calls)
		}
	}
}

// freshMeasured is the go test line verify asks for: with -count=1, and
// with the cover profile it reads the coverage from.
const freshMeasured = "go test -count=1 -coverprofile=" + goFolder +
	"/go-plain.out ./..."

// cachedGoTest is whether the call is a go test go's cache may answer.
func cachedGoTest(call string) bool {
	return strings.HasPrefix(call, "go test ") &&
		!strings.Contains(call, "-count=1")
}

// fresh tests with a floor: each group is fresh and keeps its profile.
func TestFreshCheckGivesEachGroupCountOne(t *testing.T) {
	t.Parallel()
	fake := rapidFake()
	cfg := dotted(t, "rapid checks 2", "cover 10")
	err := checkWith(gateHere(t), cfg, fake.run, &bytes.Buffer{},
		coverAsk{fresh: true})
	if err != nil || testRuns(fake.calls) != bothGroups {
		t.Fatalf("%v, calls %q", err, fake.calls)
	}
	for _, call := range fake.calls {
		if strings.HasPrefix(call, "go test ") &&
			!strings.HasPrefix(call, "go test -count=1 -coverprofile=") {
			t.Errorf("not fresh, or no profile: %s", call)
		}
	}
}

// a group that passes but writes no profile is named with its path, not
// left as a bare missing file.
func TestAGroupThatWroteNoProfileIsNamed(t *testing.T) {
	t.Parallel()
	dir := gateTree(t)
	fake := rapidFake()
	delete(fake.profiles, "example.com/m/a")
	cfg := dotted(t, "rapid checks 2", "cover 10")
	err := check(repoAt(dir), cfg, fake.run, &bytes.Buffer{})
	path := filepath.Join(dir, goFolder, "go-rapid.out")
	want := "go test of the rapid packages passed but wrote no profile at " +
		path
	if !errors.Is(err, os.ErrNotExist) || err == nil ||
		!strings.Contains(err.Error(), want) {
		t.Errorf("err %v, want %q", err, want)
	}
}
