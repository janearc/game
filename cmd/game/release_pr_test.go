package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// githubFixture is a clone whose git is a mock that sends the GitHub url
// to a bare repository on disk, so a push to it stays on this machine.
func githubFixture(t *testing.T) (one repo.Repo, dist string, url string) {
	t.Helper()
	one, _, _, bare := stickyFixture(t)
	runner := translatedRunner(t, githubDist, bare)
	return repo.At(one.Dir(), runner), bare, githubDist
}

// hubFor is a mock GitHub, which fails the test on any call it was not
// told to expect.
func hubFor(t *testing.T) *Mockgithub {
	t.Helper()
	return NewMockgithub(gomock.NewController(t))
}

// preparedAt prepares v1 in the clone for the dist url in the config.
func preparedAt(t *testing.T, one repo.Repo, url string) {
	t.Helper()
	cfg := cfgFor(t, "ada", "", url)
	if err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, io.Discard,
		testCommit, testBuilt); err != nil {
		t.Fatal(err)
	}
}

// refsOn is every ref dist has, one to a line.
func refsOn(t *testing.T, dist string) string {
	t.Helper()
	return gitAt(t, dist, "for-each-ref", "--format=%(refname)")
}

// --pr pushes a branch and the tag, leaves main, and opens the request
// with the arguments the design gives.
func TestReleasePushPrOpensAPullRequest(t *testing.T) {
	one, dist, url := githubFixture(t)
	hub := hubFor(t)
	want := pullRequestOf("owner/repo", "x", "v1")
	hub.EXPECT().OpenPullRequest(want).Return(ghURL, nil).Times(count.One)
	preparedAt(t, one, url)
	cfg := cfgFor(t, "ada", "", url)
	var said bytes.Buffer
	err := releasePushVia(one, cfg, "v1", pushWays{publish: true, pr: true},
		hub, &said, testCommit, testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	commit := gitAt(t, dist, "rev-parse", "refs/heads/release/v1")
	if refs := refsOn(t, dist); refs != "refs/heads/release/v1\n"+
		"refs/tags/v1" {
		t.Errorf("dist has refs:\n%s", refs)
	}
	wantSaid := "dist (clean): " + url + ": release/v1 at " +
		repo.Short(commit) + ", tagged v1\npull request: " + ghURL + "\n"
	if said.String() != wantSaid {
		t.Errorf("said:\n%s\nwant:\n%s", said.String(), wantSaid)
	}
	got := want.args()
	words := []string{"pr", "create", "--repo", "owner/repo", "--base",
		"main", "--head", "release/v1", "--title", "x v1", "--body",
		prBody("x", "v1")}
	if strings.Join(got, "|") != strings.Join(words, "|") {
		t.Errorf("gh would be given %q, want %q", got, words)
	}
	for _, phrase := range []string{"game's release x v1",
		"merge commit", "not squash or rebase"} {
		if !strings.Contains(prBody("x", "v1"), phrase) {
			t.Errorf("the body does not say %q", phrase)
		}
	}
}

// when gh fails the branch and tag are already there, and the error
// says so and gives the command to run by hand.
func TestReleasePushPrSaysWhatToDoWhenGhFails(t *testing.T) {
	one, dist, url := githubFixture(t)
	hub := hubFor(t)
	hub.EXPECT().OpenPullRequest(pullRequestOf("owner/repo", "x", "v1")).
		Return("", errors.New("gh: no network")).Times(count.One)
	preparedAt(t, one, url)
	cfg := cfgFor(t, "ada", "", url)
	err := releasePushVia(one, cfg, "v1", pushWays{publish: true, pr: true},
		hub, io.Discard, testCommit, testBuilt)
	if err == nil {
		t.Fatal("a failing gh gave no error")
	}
	for _, want := range []string{"release/v1", "already", "v1",
		"gh pr create --repo owner/repo --base main --head release/v1",
		"gh: no network"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not say %q:\n%v", want, err)
		}
	}
	if refs := refsOn(t, dist); !strings.Contains(refs,
		"refs/heads/release/v1") {
		t.Errorf("the branch is not on dist:\n%s", refs)
	}
}

// a dist that is not on github refuses --pr before anything is sent.
func TestReleasePushPrRefusesADistThatIsNotGithub(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	hub := hubFor(t)
	preparedAt(t, one, dist)
	cfg := cfgFor(t, "ada", "", dist)
	err := releasePushVia(one, cfg, "v1", pushWays{publish: true, pr: true},
		hub, io.Discard, testCommit, testBuilt)
	if err == nil || !strings.Contains(err.Error(),
		"--pr opens a pull request on GitHub") ||
		!strings.Contains(err.Error(), dist) {
		t.Fatalf("want the refusal naming --pr and %s, got %v", dist, err)
	}
	if refs := refsOn(t, dist); refs != "" {
		t.Errorf("a refused --pr sent refs:\n%s", refs)
	}
}

// when main already holds the commit, --pr sends nothing, opens
// nothing, and says so.
func TestReleasePushPrSkipsWhatMainHolds(t *testing.T) {
	one, dist, url := githubFixture(t)
	hub := hubFor(t)
	preparedAt(t, one, url)
	cfg := cfgFor(t, "ada", "", url)
	err := releasePushVia(one, cfg, "v1", pushWays{publish: true}, hub,
		io.Discard, testCommit, testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	before := refsOn(t, dist)
	var said bytes.Buffer
	err = releasePushVia(one, cfg, "v1", pushWays{publish: true, pr: true},
		hub, &said, testCommit, testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	if after := refsOn(t, dist); after != before {
		t.Errorf("dist changed from\n%s\nto\n%s", before, after)
	}
	if !strings.Contains(said.String(), "nothing pushed") ||
		!strings.Contains(said.String(), "no pull request") {
		t.Errorf("game did not say it skipped:\n%s", said.String())
	}
}

// gh is given the words the design gives, and a person who runs it by
// hand is given the same ones.
func TestAPullRequestIsGhsWordsAndTheCommandByHand(t *testing.T) {
	t.Parallel()
	pr := pullRequestOf("owner/repo", "x", "v1")
	want := "gh pr create --repo owner/repo --base main --head release/v1 " +
		"--title 'x v1' --body 'This is game'\\''s release x v1. Merge it " +
		"with a merge commit, not squash or rebase, so the tagged commit " +
		"stays in main'\\''s history.'"
	if pr.byHand() != want {
		t.Errorf("by hand:\n%s\nwant\n%s", pr.byHand(), want)
	}
}

// The recovery command is copied into a shell after a failed request.
// Names containing shell syntax must arrive as words, never as commands.
func TestPullRequestCommandKeepsShellSyntaxLiteral(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Fatalf("the recovery command needs sh to be tested: %v", err)
	}
	dir := t.TempDir()
	gh := filepath.Join(dir, "gh")
	if err := os.WriteFile(gh, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "ran")
	pr := pullRequestOf("owner/repo", "a'$(touch "+marker+")`echo oops`", "v1")
	cmd := exec.Command("sh", "-c", pr.byHand())
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if !reflect.DeepEqual(got, pr.args()) {
		t.Errorf("got arguments %q, want %q", got, pr.args())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("shell substitution ran: %v", err)
	}
}

// --sign with no signing key refuses, and dist is left as it was.
func TestReleasePushSignRefusesWithoutAKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	cfg := cfgFor(t, "ada", "", dist)
	err := releasePush(one, cfg, "v1", pushWays{sign: true}, io.Discard,
		testCommit, testBuilt)
	if err == nil || !strings.Contains(err.Error(), "user.signingkey") {
		t.Fatalf("want the signing key refusal, got %v", err)
	}
	if refs := refsOn(t, dist); refs != "" {
		t.Errorf("a refused --sign sent refs:\n%s", refs)
	}
}

// the dist urls --pr reads are in testdata/githubs.txt, each with the
// owner and repository it names, or a dash for a url that names none.
func TestGithubRepoReadsTheForms(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/githubs.txt")
	if err != nil {
		t.Fatal(err)
	}
	read := count.Nothing
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		url, want, _ := strings.Cut(line, " ")
		got, err := githubRepo(url)
		read++
		if want == "-" {
			if err == nil {
				t.Errorf("%s: read as %s, want a refusal", url, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", url, got, err, want)
		}
	}
	if count.None(read) {
		t.Error("testdata/githubs.txt holds no urls")
	}
}

// --sign and --pr belong to push, as --publish does, and the other
// forms refuse them.
func TestReleaseSignAndPrFitOnlyPush(t *testing.T) {
	t.Parallel()
	for _, flag := range []string{"--sign", "--pr"} {
		name := strings.TrimPrefix(flag, "--")
		push := mustCall(t, "release", []string{"push", "v1", flag})
		if err := releaseFlagsFit("push", push); err != nil {
			t.Errorf("push %s: %v", flag, err)
		}
		for _, form := range []string{"", "diff", "stack"} {
			words := []string{"v1", flag}
			if form != "" {
				words = []string{form, "v1", flag}
			}
			call := mustCall(t, "release", words)
			want := strings.TrimSpace("release "+form) + ": --" + name +
				" is a flag it does not take"
			err := releaseFlagsFit(form, call)
			if err == nil || err.Error() != want {
				t.Errorf("%v: %v, want %q", words, err, want)
			}
		}
	}
}
