package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/count"
)

// a signed PR release uses the resolved destination and leaves no local tag.
func TestReleasePushSignedPrUsesResolvedDestination(t *testing.T) {
	sshKeygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen is unavailable")
	}
	one, dist, url := githubFixture(t)
	key := filepath.Join(t.TempDir(), "key")
	if output, err := exec.Command(sshKeygen, "-q", "-t", "ed25519",
		"-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("generate key: %v: %s", err, output)
	}
	gitAt(t, one.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, one.Dir(), "config", "gpg.ssh.program", sshKeygen)
	gitAt(t, one.Dir(), "config", "user.signingkey", key)
	preparedAt(t, one, url)
	hub := hubFor(t)
	hub.EXPECT().OpenPullRequest(pullRequestOf("owner/repo", "x", "v1")).
		Return(ghURL, nil).Times(count.One)
	cfg := cfgFor(t, "ada", "", url)
	ways := pushWays{publish: true, pr: true, sign: true}
	if err := releasePushVia(one, cfg, "v1", ways, hub, io.Discard,
		testCommit, testBuilt); err != nil {
		t.Fatal(err)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	signers := filepath.Join(t.TempDir(), "allowed-signers")
	if err := os.WriteFile(signers, append([]byte("one@example.invalid "),
		pub...), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "-c", "gpg.format=ssh", "-c",
		"gpg.ssh.program="+sshKeygen, "-c",
		"gpg.ssh.allowedSignersFile="+signers, "verify-tag",
		"refs/tags/v1")
	cmd.Dir = dist
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("verify signed tag: %v: %s", err, output)
	}
	if refs := refsOn(t, dist); refs != "refs/heads/release/v1\nrefs/tags/v1" {
		t.Fatalf("unexpected refs: %s", refs)
	}
	if got := gitAt(t, one.Dir(), "tag", "-l"); got != "" {
		t.Fatalf("local tag was created: %s", got)
	}
}
