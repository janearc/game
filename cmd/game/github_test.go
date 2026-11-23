package main

import (
	"errors"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
)

// ghAt is GitHub through a mock gh, which fails the test on any call it
// was not told to expect. no test starts gh.
func ghAt(t *testing.T, dir string) (ghCLI, *MockghRunner) {
	t.Helper()
	mock := NewMockghRunner(gomock.NewController(t))
	return ghCLI{dir: dir, run: mock}, mock
}

// gh's url comes back trimmed of the newline it prints, and gh is asked
// in the clone with the arguments of the pull request.
func TestOpenPullRequestGivesTheTrimmedURL(t *testing.T) {
	cli, mock := ghAt(t, "/clone")
	pr := pullRequestOf("owner/repo", "x", "v1")
	mock.EXPECT().Run("/clone", pr.args()).
		Return("  "+ghURL+"\n", "a warning\n", nil).Times(count.One)
	got, err := cli.OpenPullRequest(pr)
	if err != nil || got != ghURL {
		t.Errorf("got %q, %v, want %q", got, err, ghURL)
	}
}

// gh's failure carries what gh said on standard error, trimmed, after
// the error itself.
func TestOpenPullRequestFailureCarriesGhsStderr(t *testing.T) {
	cli, mock := ghAt(t, "/clone")
	pr := pullRequestOf("owner/repo", "x", "v1")
	failed := errors.New("exit status 1")
	mock.EXPECT().Run("/clone", pr.args()).Return("", "\n no permission \n",
		failed).Times(count.One)
	got, err := cli.OpenPullRequest(pr)
	if got != "" || err == nil ||
		err.Error() != "exit status 1: no permission" || !errors.Is(err, failed) {
		t.Errorf("got %q, %v", got, err)
	}
}

// a failure gh said nothing about is the error as it is, with no colon
// and nothing after it.
func TestOpenPullRequestFailureWithoutStderrIsTheError(t *testing.T) {
	cli, mock := ghAt(t, "/clone")
	pr := pullRequestOf("owner/repo", "x", "v1")
	failed := errors.New("gh not found")
	mock.EXPECT().Run("/clone", pr.args()).Return("", " \n", failed).
		Times(count.One)
	got, err := cli.OpenPullRequest(pr)
	if got != "" || !errors.Is(err, failed) ||
		err.Error() != "gh not found" {
		t.Errorf("got %q, %v", got, err)
	}
}
