package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/repo"
)

func signingTree(t *testing.T) repo.Repo {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("SSH_AUTH_SOCK", "")
	here := freshTree(t, "game", map[string]string{"cmd/game/main.go": "package main\n"})
	if err := os.MkdirAll(here.Path("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	return here
}

// fakeBuild gives the staging path bytes so the signing path uses a real
// signer and verifier without compiling a second Game.
func fakeBuild(dir, name string, args ...string) (string, error) {
	if name == "go" {
		for i, arg := range args {
			if arg == "-o" && i+1 < len(args) {
				path := args[i+1]
				if !filepath.IsAbs(path) {
					path = filepath.Join(dir, path)
				}
				return "", os.WriteFile(path, []byte("new binary"), 0o755)
			}
		}
	}
	return "", nil
}

func TestGameBuildUsesTheSelfSigningPath(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	here, cfg := gameTree(t, "game")
	if err := os.WriteFile(here.Path("go.mod"), []byte("module github.com/janearc/game\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(here.Path("cmd/game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(here.Path("cmd/game/main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	if err := buildBinaries(here, cfg, "", fakeBuild, &said, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said.String(), "game is unsigned") || !strings.Contains(said.String(), "build: bin/game") {
		t.Fatalf("self build did not report signing status: %q", said.String())
	}
}

func TestDifferentGameModuleDoesNotTriggerSelfSigning(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	here, cfg := gameTree(t, "game")
	if err := os.MkdirAll(here.Path("cmd/game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(here.Path("go.mod"), []byte("module example.test/game\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	if err := buildBinaries(here, cfg, "", fakeBuild, &said, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(said.String(), "unsigned") || strings.Contains(said.String(), "signed bin/game") {
		t.Fatalf("another module triggered self-signing: %s", said.String())
	}
}

func TestGameModuleIdentityAcceptsQuotedModule(t *testing.T) {
	here := signingTree(t)
	for text, want := range map[string]bool{
		"// module github.com/janearc/game\nmodule example.test/game\n": false,
		"module github.com/janearc/game\n":                              true,
		"module \"github.com/janearc/game\"\n":                          true,
		"module `github.com/janearc/game` // comment\n":                 true,
	} {
		if err := os.WriteFile(here.Path("go.mod"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := isGameModule(here); got != want {
			t.Errorf("module %q = %v, want %v", text, got, want)
		}
	}
}

func TestBuildRecordsRecognizedAgentSessions(t *testing.T) {
	here := signingTree(t)
	for _, tc := range []struct{ claude, codex, keel, want string }{
		{"c0decafe-11", "a1b2c3d4-22", "01234567-33", "s/c0decafe on "},
		{"", "a1b2c3d4-22", "01234567-33", "s/a1b2c3d4 on "},
		{"bad session", "", "01234567-33", "s/01234567 on "},
		{"", "", "", "no session on "},
	} {
		t.Setenv("CLAUDE_CODE_SESSION_ID", tc.claude)
		t.Setenv("CODEX_THREAD_ID", tc.codex)
		t.Setenv("KEEL_SID", tc.keel)
		if got := madeBy(here); !strings.HasPrefix(got, tc.want) {
			t.Errorf("session %q/%q/%q: %q, want %q", tc.claude, tc.codex, tc.keel, got, tc.want)
		}
	}
}

func TestSelfBuildSignsARealGoExecutable(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GOWORK", "off")
	t.Setenv("SSH_AUTH_SOCK", "")
	here := freshTree(t, "game", map[string]string{
		"go.mod":           "module testgame\n\ngo 1.22\n",
		"cmd/game/main.go": "package main\nfunc main() {}\n",
	})
	if err := os.MkdirAll(here.Path("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	key := makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", key)
	calls := countBuildSigns(t)
	if err := buildSelf(here, "", run, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(here.Path("bin/game"))
	if err != nil {
		t.Fatal(err)
	}
	if err := buildSelf(here, "", run, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(here.Path("bin/game"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("identical source produced different signed executable bytes")
	}
	if got := signCalls(t, calls); got != 1 {
		t.Fatalf("identical real build signed %d times", got)
	}
	if err := exec.Command(here.Path("bin/game")).Run(); err != nil {
		t.Fatalf("built binary: %v", err)
	}
	public, err := signingPublic(here.Dir(), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkBuildSignature(here.Dir(), here.Path("bin/game"), here.Path("bin/game.sig"), public); err != nil {
		t.Fatal(err)
	}
}

func makeSigningKey(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen unavailable")
	}
	key := filepath.Join(t.TempDir(), "key")
	cmd := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("test key: %v: %s", err, out)
	}
	return key
}

func oldBuild(t *testing.T, here repo.Repo) {
	t.Helper()
	if err := os.WriteFile(here.Path("bin/game"), []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(here.Path("bin/game.sig"), []byte("old signature"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func checkOldBuild(t *testing.T, here repo.Repo) {
	t.Helper()
	for name, want := range map[string]string{"game": "old binary", "game.sig": "old signature"} {
		data, err := os.ReadFile(here.Path("bin", name))
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q: %v", name, data, err)
		}
	}
}

func TestSelfBuildSignsWithConfiguredGitSSHKey(t *testing.T) {
	here := signingTree(t)
	key := makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", key)
	oldBuild(t, here)
	var said bytes.Buffer
	if err := buildSelf(here, "", fakeBuild, &said); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said.String(), "signed bin/game") {
		t.Fatalf("said %q", said.String())
	}
	public, err := signingPublic(here.Dir(), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkBuildSignature(here.Dir(), here.Path("bin/game"), here.Path("bin/game.sig"), public); err != nil {
		t.Fatal(err)
	}
	sigInfo, err := os.Stat(here.Path("bin/game.sig"))
	if err != nil || sigInfo.Mode().Perm() != 0o644 {
		t.Fatalf("signature permissions: %v %v", sigInfo, err)
	}
	body, err := os.ReadFile(here.Path("bin/game"))
	if err != nil || string(body) != "new binary" {
		t.Fatalf("binary %q: %v", body, err)
	}
	info, err := os.Stat(here.Path("bin/game"))
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("built game is not executable: %v %v", info, err)
	}
}

// The inline public-key form goes through a private, disposable ssh-agent,
// just as a hardware-backed key does, without using the operator's agent.
func TestSelfBuildSignsWithAnInlineAgentKey(t *testing.T) {
	here := signingTree(t)
	key := makeSigningKey(t)
	if _, err := exec.LookPath("ssh-agent"); err != nil {
		t.Skip("ssh-agent unavailable")
	}
	dir, err := os.MkdirTemp("/tmp", "game-agent-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "agent.sock")
	agent := exec.Command("ssh-agent", "-D", "-a", socket)
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { agent.Process.Kill(); agent.Wait() })
	until := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		if time.Now().After(until) {
			t.Fatal("test agent did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Setenv("SSH_AUTH_SOCK", socket)
	add := exec.Command("ssh-add", key)
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("add test key: %v: %s", err, out)
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", strings.TrimSpace(string(public)))
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := checkBuildSignature(here.Dir(), here.Path("bin/game"), here.Path("bin/game.sig"), strings.TrimSpace(string(public))); err != nil {
		t.Fatal(err)
	}
	// A repeat build with the same bytes and key does not need the agent.
	if err := agent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := agent.Wait(); err == nil {
		t.Fatal("test agent did not stop")
	}
	t.Setenv("SSH_AUTH_SOCK", "")
	var said bytes.Buffer
	if err := buildSelf(here, "", fakeBuild, &said); err != nil {
		t.Fatalf("matching signed build unexpectedly needed the agent: %v", err)
	}
	if !strings.Contains(said.String(), "existing signature") {
		t.Fatalf("reuse was not reported: %s", said.String())
	}
}

func TestSigningKeyRejectsExtraPrincipals(t *testing.T) {
	key := makeSigningKey(t)
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := canonicalPublic(strings.TrimSpace(string(public)) + "\ngame-build ssh-ed25519 malicious"); err == nil {
		t.Fatal("multiple principals were accepted")
	}
}

func TestSelfBuildWithoutKeySaysUnsignedAndRemovesOldSignature(t *testing.T) {
	here := signingTree(t)
	oldBuild(t, here)
	var said bytes.Buffer
	if err := buildSelf(here, "", fakeBuild, &said); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said.String(), "unsigned") {
		t.Fatalf("said %q", said.String())
	}
	if _, err := os.Stat(here.Path("bin/game.sig")); !os.IsNotExist(err) {
		t.Fatalf("old signature remains: %v", err)
	}
}

func TestSelfBuildWithFailingSignerKeepsThePreviousPair(t *testing.T) {
	here := signingTree(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	key := makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "user.signingkey", key)
	fakeSSHKeygen(t, "exit 1")
	oldBuild(t, here)
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err == nil {
		t.Fatal("signer failure passed")
	}
	checkOldBuild(t, here)
}

func TestSelfBuildWithoutAgentKeepsPreviousSignedPair(t *testing.T) {
	here := signingTree(t)
	key := makeSigningKey(t)
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", strings.TrimSpace(string(public)))
	oldBuild(t, here)
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err == nil {
		t.Fatal("public key with no agent was accepted")
	}
	checkOldBuild(t, here)
}

func TestSelfBuildRejectsSuccessfulSignerWithBadOutput(t *testing.T) {
	here := signingTree(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	key := makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "user.signingkey", key)
	fakeSSHKeygen(t, "exit 0")
	oldBuild(t, here)
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err == nil {
		t.Fatal("empty signature passed")
	}
	checkOldBuild(t, here)
}

func TestInlineSigningKeyGetsPrivateTemporaryFile(t *testing.T) {
	path, clean, err := signingKey(t.TempDir(), "key::ssh-ed25519 test-public-key")
	if err != nil {
		t.Fatal(err)
	}
	defer clean()
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "ssh-ed25519 test-public-key\n" {
		t.Fatalf("key %q: %v", body, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key permissions: %v %v", info, err)
	}
}

// fakeSSHKeygen replaces signing only; verification remains the real tool.
func fakeSSHKeygen(t *testing.T, sign string) {
	t.Helper()
	real, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$2\" = sign ]; then " + sign + "; fi\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh-keygen"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestSelfBuildRejectsAValidSignatureFromTheWrongKey(t *testing.T) {
	here := signingTree(t)
	wanted := makeSigningKey(t)
	wrong := makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", wanted)
	real, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Fatal(err)
	}
	fakeSSHKeygen(t, "exec "+real+" -Y sign -n build -f "+wrong)
	oldBuild(t, here)
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err == nil {
		t.Fatal("wrong key passed")
	}
	checkOldBuild(t, here)
}
