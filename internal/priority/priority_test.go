package priority

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testEntry = "0000000001-123"

func approval(t *testing.T) (Request, []byte, string) {
	t.Helper()
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen is unavailable")
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	cmd := exec.Command(keygen, "-q", "-t", "ed25519", "-N", "", "-f", key)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make a test key: %v: %s", err, out)
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	signers := filepath.Join(dir, "allowed")
	if err := os.WriteFile(signers, append([]byte("ada "), public...), 0o600); err != nil {
		t.Fatal(err)
	}
	request, err := New(strings.Repeat("c", 64), "gpu", "ticket-123",
		strings.Repeat("a", 64), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	signature, err := Sign(context.Background(), request, key, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	return request, signature, signers
}

func accept(request Request, signature []byte, signers, spent string,
	now time.Time) error {
	return VerifyAndConsume(context.Background(), request, signature,
		request.Queue, request.Lane, request.Ticket, testEntry, request.Digest,
		signers, "ada", spent, func() time.Time { return now })
}

func TestApprovalMatchesItsTicketAndIsConsumedOnce(t *testing.T) {
	request, signature, signers := approval(t)
	spent := t.TempDir()
	if err := accept(request, signature, signers, spent, time.Now()); err != nil {
		t.Fatal(err)
	}
	if matched, err := ConsumedFor(spent, request, testEntry); err != nil || !matched {
		t.Fatalf("accepted request has no matching marker: %v %v", matched, err)
	}
	other := request
	other.Ticket = "different-ticket"
	if matched, err := ConsumedFor(spent, other, testEntry); err != nil || matched {
		t.Fatalf("another ticket matched the marker: %v %v", matched, err)
	}
	if matched, err := ConsumedFor(spent, request, "different-entry"); err != nil || matched {
		t.Fatalf("another queue entry matched the marker: %v %v", matched, err)
	}
	if err := accept(request, signature, signers, spent, time.Now()); err == nil ||
		!strings.Contains(err.Error(), "already consumed") {
		t.Fatalf("replay was not refused: %v", err)
	}
}

func TestQueuedApprovalStartsOnlyOnce(t *testing.T) {
	request, signature, signers := approval(t)
	spent := t.TempDir()
	if err := accept(request, signature, signers, spent, time.Now()); err != nil {
		t.Fatal(err)
	}
	queued := func() error {
		return VerifyQueued(context.Background(), request, signature, request.Queue,
			request.Lane, request.Ticket, testEntry, request.Digest, signers, "ada", spent)
	}
	if err := queued(); err != nil {
		t.Fatalf("accepted ticket could not wait: %v", err)
	}
	var group sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		group.Go(func() { results <- MarkStarted(spent, request, testEntry) })
	}
	group.Wait()
	close(results)
	started := 0
	for err := range results {
		if err == nil {
			started++
		}
	}
	if started != 1 {
		t.Fatalf("grant started %d times, want one", started)
	}
	if err := queued(); err == nil {
		t.Fatal("started grant still has priority")
	}
}

func TestApprovalExpiringDuringVerificationIsNotConsumed(t *testing.T) {
	request, signature, signers := approval(t)
	spent := t.TempDir()
	calls := 0
	clock := func() time.Time {
		calls++
		if calls == 1 {
			return time.Unix(request.Issued, 0)
		}
		return time.Unix(request.Expires, 0)
	}
	err := VerifyAndConsume(context.Background(), request, signature, request.Queue,
		request.Lane, request.Ticket, testEntry, request.Digest, signers, "ada", spent, clock)
	if err == nil {
		t.Fatal("an expired approval passed after verification")
	}
	if _, err := os.Lstat(filepath.Join(spent, request.Nonce)); !os.IsNotExist(err) {
		t.Fatalf("expired request consumed its nonce: %v", err)
	}
}

func TestApprovalCannotMoveToAnotherLaneTicketOrJob(t *testing.T) {
	request, signature, signers := approval(t)
	for _, fields := range [][4]string{
		{strings.Repeat("d", 64), request.Lane, request.Ticket, request.Digest},
		{request.Queue, "tests", request.Ticket, request.Digest},
		{request.Queue, request.Lane, "other-ticket", request.Digest},
		{request.Queue, request.Lane, request.Ticket, strings.Repeat("b", 64)},
	} {
		err := VerifyAndConsume(context.Background(), request, signature,
			fields[0], fields[1], fields[2], testEntry, fields[3], signers, "ada", t.TempDir(), time.Now)
		if err == nil || !strings.Contains(err.Error(), "does not match") {
			t.Fatalf("moved approval passed: %v", err)
		}
	}
}

func TestApprovalRejectsChangedMessageAndUntrustedKey(t *testing.T) {
	request, signature, signers := approval(t)
	changed := request
	changed.Ticket = "different-ticket"
	if err := accept(changed, signature, signers, t.TempDir(), time.Now()); err == nil {
		t.Fatal("a changed signed message passed")
	}
	_, _, otherSigners := approval(t)
	if err := accept(request, signature, otherSigners, t.TempDir(), time.Now()); err == nil {
		t.Fatal("an untrusted signature passed")
	}
}

func TestApprovalRejectsEarlyExpiredAndMalformedRequests(t *testing.T) {
	request, signature, signers := approval(t)
	for _, now := range []time.Time{
		time.Unix(request.Issued-1, 0), time.Unix(request.Expires, 0),
	} {
		if err := accept(request, signature, signers, t.TempDir(), now); err == nil {
			t.Fatal("an approval outside its lifetime passed")
		}
	}
	request.Nonce = "../not-a-nonce"
	if err := accept(request, signature, signers, t.TempDir(), time.Now()); err == nil {
		t.Fatal("a malformed nonce passed")
	}
}

func TestConsumedMarkerDoesNotFollowSymlinks(t *testing.T) {
	request, _, _ := approval(t)
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "target"), filepath.Join(dir, request.Nonce)); err != nil {
		t.Fatal(err)
	}
	if matched, err := ConsumedFor(dir, request, testEntry); err == nil || matched {
		t.Fatalf("symlink marker was accepted: %v %v", matched, err)
	}
}

func TestCancelledApprovalDoesNotSpendItsNonce(t *testing.T) {
	request, signature, signers := approval(t)
	spent := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := VerifyAndConsume(ctx, request, signature, request.Queue,
		request.Lane, request.Ticket, testEntry, request.Digest, signers, "ada", spent, time.Now)
	if err == nil {
		t.Fatal("cancelled verification passed")
	}
	if _, err := os.Lstat(filepath.Join(spent, request.Nonce)); !os.IsNotExist(err) {
		t.Fatalf("cancelled request spent its nonce: %v", err)
	}
}

// TestApprovalChild is invoked by TestApprovalCanOnlyBeConsumedByOneProcess.
func TestApprovalChild(t *testing.T) {
	path := os.Getenv("GAME_PRIORITY_CHILD")
	if path == "" {
		return
	}
	body, err := os.ReadFile(filepath.Join(path, "request"))
	if err != nil {
		t.Fatal(err)
	}
	var request Request
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	signature, err := os.ReadFile(filepath.Join(path, "signature"))
	if err != nil {
		t.Fatal(err)
	}
	err = accept(request, signature, filepath.Join(path, "allowed"),
		filepath.Join(path, "spent"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
}

func TestApprovalCanOnlyBeConsumedByOneProcess(t *testing.T) {
	request, signature, signers := approval(t)
	dir := t.TempDir()
	body, err := request.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	allowed, err := os.ReadFile(signers)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"request": body, "signature": signature, "allowed": allowed,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var group sync.WaitGroup
	results := make(chan string, 8)
	for range 8 {
		group.Go(func() {
			child := exec.Command(os.Args[0], "-test.run=^TestApprovalChild$")
			child.Env = append(os.Environ(), "GAME_PRIORITY_CHILD="+dir)
			out, err := child.CombinedOutput()
			if err == nil {
				results <- "accepted"
			} else {
				results <- string(out)
			}
		})
	}
	group.Wait()
	close(results)
	accepted := 0
	for result := range results {
		if result == "accepted" {
			accepted++
		} else if !strings.Contains(result, "already consumed") {
			t.Fatalf("unexpected child failure: %s", result)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d uses of one approval, want one", accepted)
	}
}
