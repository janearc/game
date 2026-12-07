package release_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
	"github.com/janearc/game/internal/repo"
)

// Another process may create its own local tag while Game is pushing. It
// must survive, and the remote must receive Game's captured tag object.
func TestPrivateTagDoesNotOverwriteConcurrentLocalTag(t *testing.T) {
	work, dist := fixture(t)
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	made, err := release.Prepare(work, opts)
	if err != nil {
		t.Fatal(err)
	}
	runner := beforeReleasePush{base: repo.Exec(), before: func() error {
		_, err := repo.Exec().Run(work.Dir(), "", nil, []string{
			"tag", "-a", "-m", "another agent", "v1", made.Commit(),
		})
		return err
	}}
	if _, err := release.Push(repo.At(work.Dir(), runner), opts); err != nil {
		t.Fatal(err)
	}
	local := gitIn(t, work.Dir(), "cat-file", "-p", "refs/tags/v1")
	remote := tagOnDist(t, dist, "v1")
	if !strings.Contains(local, "another agent") ||
		strings.Contains(remote, "another agent") ||
		!strings.Contains(remote, "x v1") {
		t.Fatalf("local tag %q, remote tag %q", local, remote)
	}
}

// A source repository's gitdir-conditional config can choose its signer;
// a temp repository at a different path must retain that effective choice.
func TestPrivateTagUsesConditionalSSHSigningConfig(t *testing.T) {
	sshKeygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen is unavailable")
	}
	aloneWithGit(t)
	work, dist := fixture(t)
	dir := t.TempDir()
	key := filepath.Join(dir, "signing-key")
	if out, err := exec.Command(sshKeygen, "-q", "-t", "ed25519",
		"-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen failed: %v %s", err, out)
	}
	config := filepath.Join(dir, "signing-config")
	contents := "[gpg]\n\tformat = ssh\n[user]\n\tsigningkey = " + key + "\n"
	if err := os.WriteFile(config, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	condition := "includeIf.gitdir:**/priv/.git.path"
	gitIn(t, work.Dir(), "config", "--local", "--add", condition, config)
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := release.Push(work, opts.Signed()); err != nil {
		t.Fatal(err)
	}
	tag := tagOnDist(t, dist, "v1")
	if !strings.Contains(tag, sshSignature) || !strings.Contains(tag, "tag v1") {
		t.Fatalf("not a signed v1 tag: %q", tag)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	signers := filepath.Join(dir, "allowed-signers")
	if err := os.WriteFile(signers, append([]byte("test@example.invalid "),
		pub...), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "-c", "gpg.format=ssh", "-c",
		"gpg.ssh.allowedSignersFile="+signers,
		"verify-tag", "refs/tags/v1")
	cmd.Dir = dist
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("signature did not verify: %v\n%s", err, out)
	}
}

// Reject process-global redirection before looking up or writing any refs.
func TestReleasePushRefusesInheritedGitRedirects(t *testing.T) {
	work, dist := fixture(t)
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, opts); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	for _, name := range []string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_INDEX_FILE",
		"GIT_NAMESPACE", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS",
		"GIT_SHALLOW_FILE", "GIT_REPLACE_REF_BASE",
		"GIT_GRAFT_FILE"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, outside)
			if _, err := release.Push(work, opts); err == nil ||
				!strings.Contains(err.Error(), name) {
				t.Fatalf("redirected Git was not refused: %v", err)
			}
			plan := release.Planned(work, opts)
			if plan.Read() || !refusedAt(plan, "Git environment") {
				t.Fatalf("plan did not refuse redirected Git: %+v", plan.Lines())
			}
		})
	}
	refs, err := work.Raw("ls-remote", "--refs", "--", dist)
	if err != nil || refs != "" {
		t.Fatalf("dist changed: %q, %v", refs, err)
	}
}

// A signer and its child can be found from the worktree root, even when
// release was invoked from a nested directory.
func TestPrivateTagFindsSignerAndChildFromWorktreeRoot(t *testing.T) {
	sshKeygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen is unavailable")
	}
	aloneWithGit(t)
	work, dist := fixture(t)
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command(sshKeygen, "-q", "-t", "ed25519",
		"-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("generate key: %v: %s", err, out)
	}
	gitIn(t, work.Dir(), "config", "gpg.format", "ssh")
	gitIn(t, work.Dir(), "config", "gpg.ssh.program", "game-signer")
	gitIn(t, work.Dir(), "config", "user.signingkey", key)
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, opts); err != nil {
		t.Fatal(err)
	}
	tools := filepath.Join(work.Dir(), "signer-tools")
	if err := os.Mkdir(tools, 0o700); err != nil {
		t.Fatal(err)
	}
	quoted := "'" + strings.ReplaceAll(sshKeygen, "'", "'\\''") + "'"
	programs := map[string]string{
		"game-signer":       "#!/bin/sh\nexec game-signer-child \"$@\"\n",
		"game-signer-child": "#!/bin/sh\nexec " + quoted + " \"$@\"\n",
	}
	for name, body := range programs {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body),
			0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", "signer-tools"+string(os.PathListSeparator)+
		string(os.PathListSeparator)+os.Getenv("PATH"))
	nested := filepath.Join(work.Dir(), "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	nestedRepo := repo.At(nested, work.Runner())
	if _, err := release.Push(nestedRepo, opts.Signed()); err != nil {
		t.Fatal(err)
	}
	tag := tagOnDist(t, dist, "v1")
	if !strings.Contains(tag, sshSignature) {
		t.Fatalf("tag was not signed: %q", tag)
	}
}

func TestPrivateTagPreservesCommitterOverride(t *testing.T) {
	aloneWithGit(t)
	work, dist := fixture(t)
	gitIn(t, work.Dir(), "config", "committer.name", "Release Builder")
	gitIn(t, work.Dir(), "config", "committer.email", "release@example.invalid")
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := release.Push(work, opts); err != nil {
		t.Fatal(err)
	}
	if tag := tagOnDist(t, dist, "v1"); !strings.Contains(tag, "tagger Release Builder <release@example.invalid>") {
		t.Fatalf("tag: %s", tag)
	}
}
