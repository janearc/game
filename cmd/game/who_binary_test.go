package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// whoKey makes a key only this test will use.
func whoKey(t *testing.T, keygen, dir, name string) string {
	t.Helper()
	key := filepath.Join(dir, name)
	cmd := exec.Command(keygen, "-q", "-t", "ed25519", "-N", "", "-f", key)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make a test key: %v: %s", err, out)
	}
	return key
}

// whoHome trusts only this test's first key.
func whoHome(t *testing.T, dir, key string) string {
	t.Helper()
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	conf := filepath.Join(home, ".config", "pzm")
	if err := os.MkdirAll(conf, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "config"),
		append([]byte("signer test :: "), pub...), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

// whoBinary copies the test binary so a signature can sit beside it.
func whoBinary(t *testing.T, dir string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	program := filepath.Join(dir, "game")
	copy, err := os.OpenFile(program, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(copy, source); err != nil {
		copy.Close()
		t.Fatal(err)
	}
	if err := copy.Close(); err != nil {
		t.Fatal(err)
	}
	return program
}

// whoSign leaves a signature beside a file using the given namespace.
func whoSign(t *testing.T, keygen, key, namespace, file string) {
	t.Helper()
	if err := os.Remove(file + ".sig"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	cmd := exec.Command(keygen, "-Y", "sign", "-n", namespace, "-f", key, file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sign test file: %v: %s", err, out)
	}
}

// checkWho runs the actual entry point and checks the signature result.
func checkWho(t *testing.T, program, home, want string, failed bool) {
	t.Helper()
	child := exec.Command(program, "--who")
	child.Env = append(os.Environ(), asMain+"=1", "HOME="+home,
		"GAME_HOME="+home)
	out, err := child.CombinedOutput()
	if (err != nil) != failed || !strings.Contains(string(out), want) {
		t.Fatalf("game --who: %v: %s; want %q, failure %v", err, out,
			want, failed)
	}
}

// A real game must check its own signature. The temporary keys, home and
// copied binary let us test it without using or modifying anyone's keys.
func TestWhoChecksTheRunningBinarySignature(t *testing.T) {
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen is unavailable")
	}
	dir := t.TempDir()
	key := whoKey(t, keygen, dir, "trusted")
	other := whoKey(t, keygen, dir, "stranger")
	home, program := whoHome(t, dir, key), whoBinary(t, dir)
	checkWho(t, program, home, "game is not signed", false)
	whoSign(t, keygen, key, "build", program)
	checkWho(t, program, home, "game was signed by test", false)
	whoSign(t, keygen, other, "build", program)
	checkWho(t, program, home, "key puzzlemouth does not know", true)
	whoSign(t, keygen, key, "git", program)
	checkWho(t, program, home, "not for a build", true)
	otherContent := filepath.Join(dir, "other-content")
	if err := os.WriteFile(otherContent, []byte("different"), 0o600); err != nil {
		t.Fatal(err)
	}
	whoSign(t, keygen, key, "build", otherContent)
	if err := os.Rename(otherContent+".sig", program+".sig"); err != nil {
		t.Fatal(err)
	}
	checkWho(t, program, home, "does not match", true)
	if err := os.WriteFile(program+".sig", []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	checkWho(t, program, home, "not an ssh signature", true)
}
