package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/priority"
	"golang.org/x/crypto/ssh"
)

func priorityPolicyFixture(t *testing.T) string {
	t.Helper()
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "priority-signers")
	body := append([]byte("ada "), ssh.MarshalAuthorizedKey(key)...)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPriorityApprovalShowsExactCommandBeforeSigning(t *testing.T) {
	approver, err := newPriorityApprover(priorityPolicyFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	key, signers := approver.key, approver.signers
	defer approver.cleanup()
	command := []string{"render", "frame one", "x\n\x1b[2J"}
	dir := t.TempDir()
	digest, _, err := priority.Describe("gpu", dir, command)
	if err != nil {
		t.Fatal(err)
	}
	request, err := priority.New(strings.Repeat("c", 64), "gpu", "ticket-1",
		digest, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	sign := func(_ context.Context, got priority.Request, path string,
		_ io.Writer) ([]byte, error) {
		if got != request || path != key {
			t.Errorf("signer received the wrong request or key")
		}
		if !strings.Contains(out.String(), `"render" "frame one" "x\n\x1b[2J"`) ||
			!strings.Contains(out.String(), "gpu lane") {
			t.Errorf("operator saw no exact escaped request before signing: %s", out.String())
		}
		return []byte("signed"), nil
	}
	got, err := approver.approve(context.Background(), request, "gpu", dir,
		command, &out, sign)
	if err != nil || string(got) != "signed" {
		t.Fatalf("approval: %q %v", got, err)
	}
	approver.cleanup()
	for _, path := range []string{key, signers} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary file remains: %s: %v", path, err)
		}
	}
}

func TestPriorityApprovalRefusesToSignAnotherCommand(t *testing.T) {
	approver, err := newPriorityApprover(priorityPolicyFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	defer approver.cleanup()
	dir := t.TempDir()
	digest, _, _ := priority.Describe("gpu", dir, []string{"safe"})
	request, err := priority.New(strings.Repeat("c", 64), "gpu", "ticket-1",
		digest, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	called := false
	sign := func(context.Context, priority.Request, string, io.Writer) ([]byte, error) {
		called = true
		return nil, nil
	}
	var out bytes.Buffer
	_, err = approver.approve(context.Background(), request, "gpu", dir,
		[]string{"different"}, &out, sign)
	if err == nil || called || out.Len() != 0 {
		t.Fatalf("another command was approved: %v, called %v, output %q",
			err, called, out.String())
	}
}
