package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// bothGroups is the go tests of a run with rapid checks: the rapid
// packages and the rest. defined here, as the two groups check makes.
const bothGroups = 2

// rapidListing is go list's answer for gateTree's packages, a having
// rapid in its tests and b not.
const rapidListing = "example.com/m/a [pgregory.net/rapid] []\n" +
	"example.com/m/b [] []\n"

// rapidProfile is the profile of the rapid group, package a, run whole.
const rapidProfile = "mode: set\nexample.com/m/a/x.go:3.1,4.2 2 1\n"

// plainProfile is the profile of the plain group, package b, half run.
const plainProfile = "mode: set\nexample.com/m/b/z.go:3.1,4.2 2 1\n" +
	"example.com/m/b/z.go:6.1,7.2 2 0\n"

// htmlProfile is a profile with a file half run.
const htmlProfile = "mode: set\nexample.com/m/a.go:3.1,4.2 2 1\n" +
	"example.com/m/a.go:6.1,7.2 2 0\n"

// goSettings is what go env says of the build settings keys ask for: a
// line for each, GOOS, GOARCH and CGO_ENABLED given, the other ten empty.
var goSettings = "\nlinux\namd64\n1\n" + strings.Repeat("\n", 10)

// goFake is a runner standing in for go. it answers go list with a
// listing, writes the profile a go test is asked for, the one whose
// package word the call holds, and fails the go tests whose package word
// is in failing, saying what that holds. a go test that passes says
// what says holds for its package words. go list -deps, as keys ask it,
// is answered with packages. it keeps every call.
type goFake struct {
	listing  string
	packages string
	profiles map[string]string
	failing  map[string]string
	says     map[string]string
	toolFail error
	calls    []string
	// running, when set, is called as each go test starts, with the words
	// it was given: the tree changing while the tests run.
	running func(dir string, args []string)
}

// run is the runner. a call through env is answered as the program env
// would run, past env's settings, and kept as it was given.
func (fake *goFake) run(dir, name string, args ...string) (string, error) {
	fake.calls = append(fake.calls, name+" "+strings.Join(args, " "))
	name, args, err := unwrapped(name, args)
	if err != nil {
		return "", err
	}
	if name != "go" {
		return "", nil
	}
	switch {
	case slices.Contains(args, "GOFLAGS"):
		return goSettings, nil
	case slices.Contains(args, "-deps"):
		return fake.packages, nil
	case slices.Contains(args, "list"):
		return fake.listing, nil
	case slices.Contains(args, "tool"):
		return "", fake.toolFail
	case slices.Contains(args, "test"):
		return fake.test(dir, args)
	}
	return "", nil
}

// unwrapped is the program a call runs and its words: past env's NAME=value
// settings when the call is env's, as is. an env call with no program word
// is an error saying so, which the fake runner hands to check.
func unwrapped(name string, args []string) (string, []string, error) {
	if name != "env" {
		return name, args, nil
	}
	at := slices.IndexFunc(args, func(arg string) bool {
		return !strings.Contains(arg, "=")
	})
	if at < 0 {
		return "", nil, fmt.Errorf("env called with no program word: %q",
			args)
	}
	return args[at], args[at+count.One:], nil
}

// test is the answer to a go test: its profile written, or its failure.
func (fake *goFake) test(dir string, args []string) (string, error) {
	if fake.running != nil {
		fake.running(dir, args)
	}
	for word, said := range fake.failing {
		if slices.Contains(args, word) {
			return said, errors.New("exit status 1")
		}
	}
	var said string
	for word, line := range fake.says {
		if slices.Contains(args, word) {
			said += line
		}
	}
	for _, arg := range args {
		file, found := strings.CutPrefix(arg, "-coverprofile=")
		if !found {
			continue
		}
		for word, profile := range fake.profiles {
			if slices.Contains(args, word) {
				return said, os.WriteFile(filepath.Join(dir, file),
					[]byte(profile), 0o600)
			}
		}
	}
	return said, nil
}

// gateHere is the repository of a gate tree.
func gateHere(t *testing.T) repo.Repo {
	t.Helper()
	return repoAt(gateTree(t))
}

// testRuns is how many go tests the calls hold.
func testRuns(calls []string) int {
	var runs int
	for _, call := range calls {
		if strings.Contains(call, "go test ") {
			runs++
		}
	}
	return runs
}

// argsCheckBy is check as pzm calls it with the words, in dir, running
// tools with by.
func argsCheckBy(t *testing.T, dir string, cfg config.Config,
	args []string, by runner, out *bytes.Buffer) error {
	t.Helper()
	call, err := parsedCall("check", args)
	if err != nil {
		return err
	}
	return checkWith(repoAt(dir), cfg, by, out, coverWanted(call))
}

// rapidFake is a goFake for gateTree with rapid checks: a in the rapid
// group, b in the plain one.
func rapidFake() *goFake {
	return &goFake{listing: rapidListing, profiles: map[string]string{
		"example.com/m/a": rapidProfile, "example.com/m/b": plainProfile}}
}

// check runs go test once for each group, and the cover floor reads that
// run: the tests are not run a second time to measure them, and the
// cache is let alone, so no -count=1.
//
// nor is the rapid group given -rapid.checks, a test flag go does not
// cache: its count goes by env, and is named in the link flags so go
// keeps one result for each count.
//
// this checks the arguments against a fake. that go caches a run given
// -coverprofile, and writes the profile from the cache, is go's own
// behaviour, confirmed by hand on go 1.27.3 and not by this test.
func TestCheckRunsEachGroupOnce(t *testing.T) {
	t.Parallel()
	plain := &goFake{profiles: map[string]string{"./...": gateProfile}}
	cfg := dotted(t, "cover 50")
	err := check(gateHere(t), cfg, plain.run, &bytes.Buffer{})
	if err != nil || testRuns(plain.calls) != count.One {
		t.Errorf("plain: %v, calls %q", err, plain.calls)
	}
	rapid := rapidFake()
	cfg = dotted(t, "rapid checks 2", "cover 50")
	err = check(gateHere(t), cfg, rapid.run, &bytes.Buffer{})
	if err != nil || testRuns(rapid.calls) != bothGroups {
		t.Errorf("rapid: %v, calls %q", err, rapid.calls)
	}
	for _, call := range slices.Concat(plain.calls, rapid.calls) {
		if strings.Contains(call, "-count=1") {
			t.Errorf("a cached run was given up: %s", call)
		}
		if strings.Contains(call, " -rapid.checks") {
			t.Errorf("a flag go will not cache: %s", call)
		}
	}
	rapidRun := rapid.calls[slices.IndexFunc(rapid.calls,
		func(call string) bool {
			return strings.Contains(call, "example.com/m/a")
		})]
	if !strings.HasPrefix(rapidRun, "env RAPID_CHECKS=2 go test ") ||
		!strings.Contains(rapidRun, "-ldflags=-X=game.rapidChecks=2") {
		t.Errorf("the rapid group's count: %s", rapidRun)
	}
}

// the floor reads the profiles of the groups, merged: a is whole in the
// rapid group, b is half run in the plain one, and only b is under. the
// merged profile has one mode line and every block.
func TestCheckFloorReadsTheMergedProfiles(t *testing.T) {
	t.Parallel()
	dir := gateTree(t)
	fake := rapidFake()
	cfg := dotted(t, "rapid checks 2", "cover 100")
	var out bytes.Buffer
	err := check(repoAt(dir), cfg, fake.run, &out)
	if !errors.Is(err, errUnderFloor) ||
		!strings.Contains(out.String(), "b: 50.0% is under") ||
		strings.Contains(out.String(), "a: ") {
		t.Errorf("err %v, said\n%s", err, out.String())
	}
	merged, rerr := os.ReadFile(filepath.Join(dir, goProfile))
	if rerr != nil {
		t.Fatal(rerr)
	}
	body := string(merged)
	if strings.Count(body, "mode:") != count.One ||
		!strings.HasPrefix(body, "mode: set\n") ||
		!strings.Contains(body, "a/x.go") ||
		!strings.Contains(body, "b/z.go:6.1,7.2 2 0") {
		t.Errorf("merged profile:\n%s", body)
	}
}

// a group failing is shown and fails check, and the other group is still
// run and shown; the floor is not read after a failure.
func TestCheckShowsEveryFailure(t *testing.T) {
	t.Parallel()
	rapidSays := "--- FAIL: TestRapidProperty\n"
	plainSays := "--- FAIL: TestPlainThing\n"
	for _, each := range []struct {
		name    string
		failing map[string]string
		want    []string
	}{
		{"both", map[string]string{"example.com/m/a": rapidSays,
			"example.com/m/b": plainSays}, []string{rapidSays, plainSays}},
		{"rapid", map[string]string{"example.com/m/a": rapidSays},
			[]string{rapidSays}},
		{"plain", map[string]string{"example.com/m/b": plainSays},
			[]string{plainSays}},
	} {
		fake := rapidFake()
		fake.failing = each.failing
		cfg := dotted(t, "rapid checks 2", "cover 100")
		var out bytes.Buffer
		err := check(gateHere(t), cfg, fake.run, &out)
		if err == nil || testRuns(fake.calls) != bothGroups ||
			strings.Contains(out.String(), "under the floor") {
			t.Errorf("%s: %v, calls %q", each.name, err, fake.calls)
		}
		for _, want := range each.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s: no %q in\n%s", each.name, want, out.String())
			}
		}
		if len(each.want) == count.One && strings.Count(
			out.String(), "--- FAIL") != count.One {
			t.Errorf("%s: said more than failed:\n%s", each.name,
				out.String())
		}
	}
}

// go test says its coverage on each ok line when it measures; check does
// not pass it on, so a floor adds nothing to what check says.
func TestCheckSaysNothingMoreForAFloor(t *testing.T) {
	t.Parallel()
	fake := &goFake{profiles: map[string]string{"./...": gateProfile}}
	var out bytes.Buffer
	said := "ok\texample.com/m/b\t0.1s\tcoverage: 100.0% of statements\n"
	got := worthSaying(said)
	if len(got) != count.One || got[count.First] != "ok\texample.com/m/b\t0.1s" {
		t.Errorf("coverage kept: %q", got)
	}
	cfg := dotted(t, "cover 10")
	if err := check(gateHere(t), cfg, fake.run, &out); err != nil ||
		out.Len() != count.Nothing {
		t.Errorf("a floor met: %v, said %q", err, out.String())
	}
}

// --cover says cover's report, file by file; without it check says none
// and measures only for a floor. with no floor, a file short is no
// failure.
func TestCheckCoverPrintsTheReport(t *testing.T) {
	t.Parallel()
	fake := &goFake{profiles: map[string]string{"./...": htmlProfile}}
	var out bytes.Buffer
	dir := tree(t, map[string]string{"go.mod": goMod})
	err := argsCheckBy(t, dir, blankConfig(), []string{"--cover"},
		fake.run, &out)
	want := "  50.0%  example.com/m/a.go (2 of 4)\n" +
		"  50.0%  total (2 of 4)\n"
	if err != nil || !strings.Contains(out.String(), want) {
		t.Errorf("--cover: %v, said\n%s", err, out.String())
	}
	plain := &goFake{profiles: fake.profiles}
	out.Reset()
	err = argsCheckBy(t, dir, blankConfig(), nil, plain.run, &out)
	if err != nil || out.Len() != count.Nothing ||
		strings.Contains(strings.Join(plain.calls, "\n"), "-coverprofile") {
		t.Errorf("plain: %v, said %q, calls %q", err, out.String(),
			plain.calls)
	}
}

// --html writes the html report beside the profile and says where, and it
// says the per-file report too, as it implies --cover. the report is
// written when a package is under the floor, which is when it is wanted.
func TestCheckHTMLWritesTheReportAndSaysWhere(t *testing.T) {
	t.Parallel()
	fake := &goFake{profiles: map[string]string{"./...": htmlProfile}}
	dir := tree(t, map[string]string{"go.mod": goMod})
	var out bytes.Buffer
	cfg := dotted(t, "cover 100")
	err := argsCheckBy(t, dir, cfg, []string{"--html"}, fake.run, &out)
	want := "go tool cover -html=" + goProfile + " -o " + goHTML
	if !errors.Is(err, errUnderFloor) ||
		fake.calls[count.Last(len(fake.calls))] != want {
		t.Errorf("err %v, calls %q", err, fake.calls)
	}
	said := "cover: html report at " + filepath.Join(dir, goHTML) + "\n"
	if !strings.Contains(out.String(), said) ||
		!strings.Contains(out.String(), "total (2 of 4)") {
		t.Errorf("said\n%s\nwant %q and the report", out.String(), said)
	}
}

// anti-test: no html unless asked for, and the tool failing is its error.
func TestCheckHTMLOnlyWhenAskedAndItsToolFailing(t *testing.T) {
	t.Parallel()
	dir := tree(t, map[string]string{"go.mod": goMod})
	fake := &goFake{profiles: map[string]string{"./...": htmlProfile}}
	err := argsCheckBy(t, dir, blankConfig(), []string{"--cover"},
		fake.run, &bytes.Buffer{})
	if err != nil || strings.Contains(strings.Join(fake.calls, "\n"),
		"go tool") {
		t.Errorf("--cover: %v, calls %q", err, fake.calls)
	}
	fake.toolFail = errors.New("no cover tool")
	err = argsCheckBy(t, dir, blankConfig(), []string{"--html"}, fake.run,
		&bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no cover tool") {
		t.Errorf("the tool failing: %v", err)
	}
}

// anti-test: failing tests are their error and leave no report, with
// --cover or --html.
func TestCheckCoverWithFailingTestsReportsNothing(t *testing.T) {
	t.Parallel()
	dir := tree(t, map[string]string{"go.mod": goMod})
	for _, flag := range []string{"--cover", "--html"} {
		fake := &goFake{profiles: map[string]string{"./...": htmlProfile},
			failing: map[string]string{"./...": "FAIL\n"}}
		var out bytes.Buffer
		err := argsCheckBy(t, dir, blankConfig(), []string{flag},
			fake.run, &out)
		if err == nil || strings.Contains(out.String(), "total") ||
			strings.Contains(strings.Join(fake.calls, "\n"), "go tool") {
			t.Errorf("%s: %v, said %q", flag, err, out.String())
		}
	}
}

// cover is no verb now; check takes its two flags.
func TestCoverIsPartOfCheck(t *testing.T) {
	t.Parallel()
	if declaredVerb("cover") || !declaredVerb("check") {
		t.Error("cover is a verb, or check is not")
	}
	var out, errs bytes.Buffer
	code := runPzm([]string{"cover"}, t.TempDir(), t.TempDir(),
		t.TempDir(), strings.NewReader(""), &out, &errs)
	if code == exitOK || out.Len() != count.Nothing ||
		errs.String() != "game: there is no verb cover\n" {
		t.Errorf("game cover: exit %d, said %q, %q", code, out.String(),
			errs.String())
	}
	out.Reset()
	code = runPzm([]string{"check", "--help"}, t.TempDir(), t.TempDir(),
		t.TempDir(), strings.NewReader(""), &out, &errs)
	if code != exitOK || !strings.Contains(out.String(), "--cover") ||
		!strings.Contains(out.String(), "--html") {
		t.Errorf("check --help: exit %d, %q", code, out.String())
	}
}
