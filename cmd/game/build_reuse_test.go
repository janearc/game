package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// countBuildSigns counts only calls that would ask the agent to sign.
func countBuildSigns(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen unavailable")
	}
	dir := t.TempDir()
	count := filepath.Join(dir, "sign-count")
	script := "#!/bin/sh\n" +
		"if [ \"$2\" = sign ]; then printf . >> \"$GAME_REUSE_SIGN_COUNT\"; fi\n" +
		"exec \"$GAME_REUSE_KEYGEN\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh-keygen"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GAME_REUSE_SIGN_COUNT", count)
	t.Setenv("GAME_REUSE_KEYGEN", real)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return count
}

func signCalls(t *testing.T, path string) int {
	t.Helper()
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(body)
}

func differentFakeBuild(dir, name string, args ...string) (string, error) {
	if name == "go" {
		for i, arg := range args {
			if arg == "-o" && i+1 < len(args) {
				path := args[i+1]
				if !filepath.IsAbs(path) {
					path = filepath.Join(dir, path)
				}
				return "", os.WriteFile(path, []byte("different binary"), 0o755)
			}
		}
	}
	return "", nil
}

func TestSelfBuildReusesOnlyMatchingBytesAndKey(t *testing.T) {
	here := signingTree(t)
	key, other := makeSigningKey(t), makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", key)
	calls := countBuildSigns(t)
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := signCalls(t, calls); got != 1 {
		t.Fatalf("first build signed %d times", got)
	}
	first, err := os.ReadFile(here.Path("bin/game.sig"))
	if err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	if err := buildSelf(here, "", fakeBuild, &said); err != nil {
		t.Fatal(err)
	}
	if got := signCalls(t, calls); got != 1 {
		t.Fatalf("unchanged build signed %d times", got)
	}
	second, err := os.ReadFile(here.Path("bin/game.sig"))
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("matching signature changed: %v", err)
	}
	if !strings.Contains(said.String(), "existing signature") {
		t.Fatalf("said %q", said.String())
	}
	if err := buildSelf(here, "", differentFakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := signCalls(t, calls); got != 2 {
		t.Fatalf("changed binary signed %d times", got)
	}
	gitAt(t, here.Dir(), "config", "user.signingkey", other)
	if err := buildSelf(here, "", differentFakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := signCalls(t, calls); got != 3 {
		t.Fatalf("changed key signed %d times", got)
	}
	public, err := signingPublic(here.Dir(), other)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkBuildSignature(here.Dir(), here.Path("bin/game"), here.Path("bin/game.sig"), public); err != nil {
		t.Fatal(err)
	}
	oldPublic, err := signingPublic(here.Dir(), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkBuildSignature(here.Dir(), here.Path("bin/game"), here.Path("bin/game.sig"), oldPublic); err == nil {
		t.Fatal("old key verified the new signature")
	}
}

func TestSelfBuildResignsDamagedSignature(t *testing.T) {
	here := signingTree(t)
	key := makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", key)
	calls := countBuildSigns(t)
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(here.Path("bin/game.sig"), []byte("damaged"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := signCalls(t, calls); got != 2 {
		t.Fatalf("damaged signature caused %d signs", got)
	}
	public, err := signingPublic(here.Dir(), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkBuildSignature(here.Dir(), here.Path("bin/game"), here.Path("bin/game.sig"), public); err != nil {
		t.Fatal(err)
	}
}

func TestSelfBuildFailedResignPreservesExistingPair(t *testing.T) {
	here := signingTree(t)
	key := makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", key)
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	binary, _ := os.ReadFile(here.Path("bin/game"))
	signature, _ := os.ReadFile(here.Path("bin/game.sig"))
	fakeSSHKeygen(t, "exit 1")
	if err := buildSelf(here, "", differentFakeBuild, &bytes.Buffer{}); err == nil {
		t.Fatal("failed signer succeeded")
	}
	gotBinary, err := os.ReadFile(here.Path("bin/game"))
	if err != nil || !bytes.Equal(binary, gotBinary) {
		t.Fatalf("binary changed: %v", err)
	}
	gotSig, err := os.ReadFile(here.Path("bin/game.sig"))
	if err != nil || !bytes.Equal(signature, gotSig) {
		t.Fatalf("signature changed: %v", err)
	}
}

func TestReuseDoesNotFollowSignatureLinkOrReadFIFO(t *testing.T) {
	for _, kind := range []string{"link", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			here := signingTree(t)
			key := makeSigningKey(t)
			gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
			gitAt(t, here.Dir(), "config", "user.signingkey", key)
			old := []byte("old binary")
			if err := os.WriteFile(here.Path("bin/game"), old, 0o755); err != nil {
				t.Fatal(err)
			}
			path := here.Path("bin/game.sig")
			if kind == "link" {
				if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), path); err != nil {
					t.Fatal(err)
				}
			} else if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Skipf("fifo unavailable: %v", err)
			}
			calls := countBuildSigns(t)
			if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err == nil {
				t.Fatal("unsafe signature source was accepted")
			}
			if signCalls(t, calls) != 0 {
				t.Fatal("unsafe source unexpectedly requested signing")
			}
			got, err := os.ReadFile(here.Path("bin/game"))
			if err != nil || !bytes.Equal(got, old) {
				t.Fatalf("binary changed: %v", err)
			}
		})
	}
}

func TestReuseVerifierFailureDoesNotPromptOrReplace(t *testing.T) {
	here := signingTree(t)
	key := makeSigningKey(t)
	gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, here.Dir(), "config", "user.signingkey", key)
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	oldBinary, err := os.ReadFile(here.Path("bin/game"))
	if err != nil {
		t.Fatal(err)
	}
	oldSig, err := os.ReadFile(here.Path("bin/game.sig"))
	if err != nil {
		t.Fatal(err)
	}
	count := countBuildSigns(t)
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$2\" = verify ]; then exit 42; fi\n" +
		"if [ \"$2\" = sign ]; then printf . >> \"$GAME_REUSE_SIGN_COUNT\"; fi\n" +
		"exec \"$GAME_REUSE_KEYGEN\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh-keygen"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err == nil {
		t.Fatal("failed verifier was ignored")
	}
	if signCalls(t, count) != 0 {
		t.Fatal("failed verifier unexpectedly requested signing")
	}
	newBinary, err := os.ReadFile(here.Path("bin/game"))
	if err != nil || !bytes.Equal(oldBinary, newBinary) {
		t.Fatalf("binary changed: %v", err)
	}
	newSig, err := os.ReadFile(here.Path("bin/game.sig"))
	if err != nil || !bytes.Equal(oldSig, newSig) {
		t.Fatalf("signature changed: %v", err)
	}
}

func TestChangedStagedBinaryCannotReplaceSignedPair(t *testing.T) {
	for _, fresh := range []bool{false, true} {
		t.Run(map[bool]string{false: "reuse", true: "new signature"}[fresh], func(t *testing.T) {
			here := signingTree(t)
			key := makeSigningKey(t)
			gitAt(t, here.Dir(), "config", "gpg.format", "ssh")
			gitAt(t, here.Dir(), "config", "user.signingkey", key)
			if err := buildSelf(here, "", fakeBuild, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			oldBinary, err := os.ReadFile(here.Path("bin/game"))
			if err != nil {
				t.Fatal(err)
			}
			oldSig, err := os.ReadFile(here.Path("bin/game.sig"))
			if err != nil {
				t.Fatal(err)
			}
			count := countBuildSigns(t)
			dir := t.TempDir()
			t.Setenv("GAME_REUSE_STAGED_BINARY", "")
			t.Setenv("GAME_REUSE_MUTATION_MARK", filepath.Join(dir, "mutated"))
			script := "#!/bin/sh\n" +
				"if [ \"$2\" = sign ]; then printf . >> \"$GAME_REUSE_SIGN_COUNT\"; fi\n" +
				"\"$GAME_REUSE_KEYGEN\" \"$@\"\nresult=$?\n" +
				"if [ \"$2\" = verify ] && [ \"$result\" = 0 ] && [ ! -e \"$GAME_REUSE_MUTATION_MARK\" ]; then\n" +
				"  printf changed >> \"$GAME_REUSE_STAGED_BINARY\"\n  touch \"$GAME_REUSE_MUTATION_MARK\"\nfi\nexit \"$result\"\n"
			if err := os.WriteFile(filepath.Join(dir, "ssh-keygen"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			builder := func(dir, name string, args ...string) (string, error) {
				if name == "go" {
					for i, arg := range args {
						if arg == "-o" && i+1 < len(args) {
							os.Setenv("GAME_REUSE_STAGED_BINARY", args[i+1])
						}
					}
				}
				if fresh {
					return differentFakeBuild(dir, name, args...)
				}
				return fakeBuild(dir, name, args...)
			}
			if err := buildSelf(here, "", builder, &bytes.Buffer{}); err == nil {
				t.Fatal("changed staged binary was published")
			}
			wantCalls := 0
			if fresh {
				wantCalls = 1
			}
			if got := signCalls(t, count); got != wantCalls {
				t.Fatalf("sign calls %d, want %d", got, wantCalls)
			}
			newBinary, err := os.ReadFile(here.Path("bin/game"))
			if err != nil || !bytes.Equal(oldBinary, newBinary) {
				t.Fatalf("binary changed: %v", err)
			}
			newSig, err := os.ReadFile(here.Path("bin/game.sig"))
			if err != nil || !bytes.Equal(oldSig, newSig) {
				t.Fatalf("signature changed: %v", err)
			}
		})
	}
}
