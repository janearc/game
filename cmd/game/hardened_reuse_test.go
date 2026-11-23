package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stubbornKeygen puts an ssh-keygen first on PATH that, the first time it
// is asked to verify, swaps the signature it is asked about for a folder
// with a file in it, which cannot be removed as a file, and says the
// signature did not match. Every other call is the real ssh-keygen.
func stubbornKeygen(t *testing.T) {
	t.Helper()
	real, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen unavailable")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "asked")
	script := "#!/bin/sh\n" +
		"if [ \"$2\" = verify ] && [ ! -e " + marker + " ]; then\n" +
		"  : > " + marker + "\n" +
		"  prev=\n" +
		"  for word in \"$@\"; do\n" +
		"    [ \"$prev\" = -s ] && signature=$word\n" +
		"    prev=$word\n" +
		"  done\n" +
		"  rm -f \"$signature\"\n" +
		"  mkdir \"$signature\"\n" +
		"  : > \"$signature/kept\"\n" +
		"  exit 1\n" +
		"fi\n" +
		"exec " + real + " \"$@\"\n"
	err = os.WriteFile(filepath.Join(dir, "ssh-keygen"), []byte(script), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// signedOnce is a checkout that has built and signed game once, the
// public key it signed with, and a staged binary that is not the one the
// signature is for.
func signedOnce(t *testing.T) (here string, public, staged string) {
	t.Helper()
	tree := signingTree(t)
	key := makeSigningKey(t)
	gitAt(t, tree.Dir(), "config", "gpg.format", "ssh")
	gitAt(t, tree.Dir(), "config", "user.signingkey", key)
	if err := buildSelf(tree, "", fakeBuild, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	public, err := signingPublic(tree.Dir(), key)
	if err != nil {
		t.Fatal(err)
	}
	staged = tree.Path("bin", ".game-build-staged")
	err = os.WriteFile(staged, []byte("another binary"), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	return tree.Dir(), public, staged
}

// a signature that does not verify is no reason to stop, and neither is
// a staged copy of it that cannot be removed: the build goes on to sign
// afresh, and the copy that stayed is said on errs.
func TestAStagedSignatureThatStaysIsSaidAndTheBuildGoesOn(t *testing.T) {
	here, public, staged := signedOnce(t)
	stubbornKeygen(t)
	var errs bytes.Buffer
	got, err := reuseBuildSignature(here, staged,
		filepath.Join(here, "bin", "game.sig"), public, &errs)
	if got != "" || err != nil {
		t.Fatalf("a mismatch with a copy that stayed: %q, %v", got, err)
	}
	if !strings.Contains(errs.String(), "a staged signature stayed") ||
		!strings.Contains(errs.String(), ".game-install-") {
		t.Errorf("what stayed was not said: %q", errs.String())
	}
}

// the anti-test: a mismatch whose staged copy is removed says nothing
// and goes on in the same way.
func TestAMismatchWithNothingLeftSaysNothing(t *testing.T) {
	here, public, staged := signedOnce(t)
	var errs bytes.Buffer
	got, err := reuseBuildSignature(here, staged,
		filepath.Join(here, "bin", "game.sig"), public, &errs)
	if got != "" || err != nil || errs.Len() != 0 {
		t.Errorf("a plain mismatch: %q, %v, said %q", got, err, errs.String())
	}
	left, _ := filepath.Glob(filepath.Join(here, "bin", ".game-install-*"))
	if len(left) != 0 {
		t.Errorf("a plain mismatch left %v", left)
	}
}
