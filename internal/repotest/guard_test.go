package repotest_test

import (
	"os"
	"testing"

	"github.com/janearc/game/internal/repotest"
)

// after QuietGit every git the process starts may use only the file
// protocol, has an ssh that fails at once, and has no agent to ask. the
// test runs no git and names no remote: it reads the environment.
func TestQuietGitKeepsGitOnThisMachine(t *testing.T) {
	t.Setenv("GIT_ALLOW_PROTOCOL", "https:ssh:file")
	t.Setenv("GIT_SSH_COMMAND", "ssh -A")
	t.Setenv("SSH_AUTH_SOCK", "/somewhere/agent.sock")
	if err := repotest.QuietGit(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("GIT_ALLOW_PROTOCOL"); got != "file" {
		t.Errorf("GIT_ALLOW_PROTOCOL is %q, want file", got)
	}
	if got := os.Getenv("GIT_SSH_COMMAND"); got != "false" {
		t.Errorf("GIT_SSH_COMMAND is %q, want false", got)
	}
	if sock, set := os.LookupEnv("SSH_AUTH_SOCK"); set {
		t.Errorf("SSH_AUTH_SOCK is still set to %q", sock)
	}
}

// the anti-test: what was set before is not what is left after. each
// value is checked before QuietGit, so the test above is shown to start
// from what git must not be given, and to change it. it reads the
// environment and runs no git.
func TestAntiQuietGitReplacesWhatWasSetBefore(t *testing.T) {
	t.Setenv("GIT_ALLOW_PROTOCOL", "https:ssh:file")
	t.Setenv("GIT_SSH_COMMAND", "ssh -A")
	t.Setenv("SSH_AUTH_SOCK", "/somewhere/agent.sock")
	if got := os.Getenv("GIT_ALLOW_PROTOCOL"); got == "file" {
		t.Fatalf("GIT_ALLOW_PROTOCOL is file before QuietGit")
	}
	if got := os.Getenv("GIT_SSH_COMMAND"); got == "false" {
		t.Fatalf("GIT_SSH_COMMAND is false before QuietGit")
	}
	if _, set := os.LookupEnv("SSH_AUTH_SOCK"); !set {
		t.Fatalf("SSH_AUTH_SOCK is not set before QuietGit")
	}
	if err := repotest.QuietGit(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("GIT_ALLOW_PROTOCOL"); got == "https:ssh:file" {
		t.Errorf("GIT_ALLOW_PROTOCOL kept %q", got)
	}
	if got := os.Getenv("GIT_SSH_COMMAND"); got == "ssh -A" {
		t.Errorf("GIT_SSH_COMMAND kept %q", got)
	}
	if sock, set := os.LookupEnv("SSH_AUTH_SOCK"); set {
		t.Errorf("SSH_AUTH_SOCK kept %q", sock)
	}
}
