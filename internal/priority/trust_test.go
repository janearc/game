package priority

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMachinePolicyTrustsOnlyItsNamedPublicKey(t *testing.T) {
	request, signature, signers := approval(t)
	policy, err := ReadPolicy(signers)
	if err != nil {
		t.Fatal(err)
	}
	key, allowed, cleanup, err := policy.Files(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if policy.Principal() != "ada" {
		t.Fatalf("trusted principal %q", policy.Principal())
	}
	for _, path := range []string{key, allowed} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("temporary public key mode: %v %v", info, err)
		}
	}
	err = VerifyAndConsume(context.Background(), request, signature, request.Queue,
		request.Lane, request.Ticket, testEntry, request.Digest, allowed,
		policy.Principal(), t.TempDir(), time.Now)
	if err != nil {
		t.Fatal(err)
	}
}

func TestMachinePolicyRefusesLinksAndWorldWritableFiles(t *testing.T) {
	_, _, signers := approval(t)
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(signers, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPolicy(link); err == nil {
		t.Fatal("symlink policy passed")
	}
	if err := os.Chmod(signers, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPolicy(signers); err == nil {
		t.Fatal("writable-by-others policy passed")
	}
}

func TestMachinePolicyRefusesExtraPrincipalsAndMalformedKeys(t *testing.T) {
	_, _, signers := approval(t)
	body, err := os.ReadFile(signers)
	if err != nil {
		t.Fatal(err)
	}
	valid := string(body)
	for _, text := range []string{
		valid + valid,
		strings.Replace(valid, "ada ", "ada,other ", 1),
		strings.Replace(valid, "ada ", "* ", 1),
		strings.Replace(valid, "ssh-ed25519", "ssh-rsa", 1),
		"ada ssh-ed25519 invalid-base64\n",
	} {
		if _, err := parsePolicy(text); err == nil {
			t.Fatalf("invalid policy passed: %q", text)
		}
	}
}

func TestPolicyFingerprintPinsPrincipalAndKeyRatherThanComment(t *testing.T) {
	_, _, signers := approval(t)
	body, err := os.ReadFile(signers)
	if err != nil {
		t.Fatal(err)
	}
	one, err := parsePolicy(string(body))
	if err != nil {
		t.Fatal(err)
	}
	two, err := parsePolicy(strings.TrimSpace(string(body)) + " another-comment\n")
	if err != nil || one.Fingerprint() != two.Fingerprint() {
		t.Fatalf("same key with changed comment: %v", err)
	}
	other, err := parsePolicy(strings.Replace(string(body), "ada ", "other ", 1))
	if err != nil || one.Fingerprint() == other.Fingerprint() {
		t.Fatalf("changed principal was not pinned: %v", err)
	}
}
