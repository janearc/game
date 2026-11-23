package lanes

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/janearc/game/internal/priority"
)

const priorityChildEnv = "GAME_PRIORITY_TEST_CHILD"

type pausedProgress struct {
	System
	armed           atomic.Bool
	entered, resume chan struct{}
}

func (paused *pausedProgress) Rewrite(file *os.File, text []byte) error {
	if !paused.armed.CompareAndSwap(true, false) {
		return paused.System.Rewrite(file, text)
	}
	if _, err := file.WriteAt(text[:1], 0); err != nil {
		return err
	}
	close(paused.entered)
	<-paused.resume
	if _, err := file.WriteAt(text[1:], 1); err != nil {
		return err
	}
	return file.Truncate(int64(len(text)))
}

func TestPriorityRunningPrefixIsStableAcrossProgress(t *testing.T) {
	run := ticket{protocol: priorityProtocol, dir: "/tree", pid: 1,
		joined:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		started: time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)}
	prefix := startedWord + " " + run.started.Format(time.RFC3339Nano) + "\n"
	previous := run.text()
	for _, update := range []func(*ticket){
		func(*ticket) {},
		func(run *ticket) { run.total = 10; run.bound = time.Minute },
		func(run *ticket) { run.done = 5 },
		func(run *ticket) { run.leaves = "/tmp/folder" },
	} {
		update(&run)
		if !strings.HasPrefix(run.text(), prefix) {
			t.Fatalf("start prefix changed: %q", run.text())
		}
		next := run.text()
		for written := 0; written <= len(prefix); written++ {
			partial := []byte(previous)
			copy(partial[:written], next[:written])
			if got := readTicket("test", string(partial)); !got.started.Equal(run.started) {
				t.Fatalf("after %d written bytes, started is %v", written, got.started)
			}
		}
		previous = next
	}
}

func TestPrioritySnapshotKeepsRunningStateDuringPartialRewrite(t *testing.T) {
	dir := priorityFixture(t)
	sys := &pausedProgress{System: Machine(), entered: make(chan struct{}), resume: make(chan struct{})}
	queue := At(filepath.Join(dir, "gpu"), sys).AtMost(1).Prioritizing(testPriorityPolicy(t, dir))
	running, err := queue.Join(Commanding(dir, "running"))
	if err != nil {
		t.Fatal(err)
	}
	defer running.Leave(false)
	if err := running.Wait(context.Background(), func(Standing) {}); err != nil {
		t.Fatal(err)
	}
	running.Estimated(10, time.Minute)
	waiting, err := queue.Join(Commanding(dir, "waiting"))
	if err != nil {
		t.Fatal(err)
	}
	defer waiting.Leave(false)
	sys.armed.Store(true)
	done := make(chan struct{})
	go func() { running.Finished(); close(done) }()
	select {
	case <-sys.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("progress write did not start")
	}
	standing, err := queue.stand("")
	close(sys.resume)
	<-done
	if err != nil || len(standing.running) != 1 || len(standing.ahead) != 1 {
		t.Fatalf("partial progress looked like waiting work: %+v %v", standing, err)
	}
}

func TestPriorityQueueChild(t *testing.T) {
	mode := os.Getenv(priorityChildEnv)
	if mode == "" {
		return
	}
	dir := os.Getenv("GAME_PRIORITY_TEST_DIR")
	id := os.Getenv("GAME_PRIORITY_TEST_ID")
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	if _, err := os.Stat(filepath.Join(dir, "two-lanes")); err == nil {
		queue.lanes = 2
		queue.most = 2
	}
	if mode == "legacy" {
		queue.priority = nil
	}
	ctx, stop := context.WithTimeout(context.Background(), 25*time.Second)
	defer stop()
	var seat *Seat
	var err error
	if mode == "priority" || mode == "denied-priority" || mode == "priority-legacy" || mode == "priority-policy" {
		run := PriorityCommanding(dir, []string{"test-command", id})
		reservation, prepErr := queue.PreparePriority(run)
		if prepErr != nil {
			t.Fatal(prepErr)
		}
		signature, signErr := priority.Sign(ctx, reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
		if signErr != nil {
			t.Fatal(signErr)
		}
		seat, err = reservation.Join(ctx, signature)
		if mode == "denied-priority" {
			if err == nil {
				seat.Leave(false)
				t.Fatal("priority accepted while a legacy waiter was visible")
			}
			if !strings.Contains(err.Error(), "priority requires") {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, id+".refused"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return
		}
	} else {
		seat, err = queue.Join(Commanding(dir, "test-command "+id))
	}
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if err := os.WriteFile(filepath.Join(dir, id+".joined"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := seat.Wait(ctx, func(Standing) {}); err != nil {
		if mode == "priority-legacy" && strings.Contains(err.Error(), "priority requires") {
			if err := os.WriteFile(filepath.Join(dir, id+".refused"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return
		}
		if mode == "priority-policy" && strings.Contains(err.Error(), "priority policy") {
			if err := os.WriteFile(filepath.Join(dir, id+".refused"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return
		}
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".started"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, id+".release")); err == nil {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func testPriorityPolicy(t *testing.T, dir string) *PriorityPolicy {
	t.Helper()
	path := filepath.Join(dir, "signers")
	trusted, err := priority.ReadPolicy(path)
	if err != nil {
		t.Fatal(err)
	}
	return &PriorityPolicy{Signers: path, Principal: "test", SpentDir: filepath.Join(dir, "spent"), PolicyPath: path, PolicyFingerprint: trusted.Fingerprint()}
}

func priorityFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen unavailable")
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	gen := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("test key: %v: %s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "signers"), append([]byte("test "), pub...), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func priorityProcess(t *testing.T, dir, id, mode string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "-test.run=^TestPriorityQueueChild$")
	cmd.Env = append(os.Environ(), priorityChildEnv+"="+mode,
		"GAME_PRIORITY_TEST_DIR="+dir, "GAME_PRIORITY_TEST_ID="+id, "SSH_AUTH_SOCK=")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		if err := cmd.Wait(); err != nil && !strings.Contains(err.Error(), "signal: killed") {
			t.Errorf("child %s: %v: %s", id, err, output.String())
		}
	})
	return cmd
}

func waitPriorityFile(t *testing.T, dir, name string) {
	t.Helper()
	until := time.Now().Add(12 * time.Second)
	for time.Now().Before(until) {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", name)
}

func releasePriority(t *testing.T, dir, id string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, id+".release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func ensureNotStarted(t *testing.T, dir, id string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, id+".started")); !os.IsNotExist(err) {
		t.Fatalf("%s started unexpectedly: %v", id, err)
	}
}

func TestPriorityJumpsAnAlreadyBlockedWaiterAcrossProcesses(t *testing.T) {
	dir := priorityFixture(t)
	priorityProcess(t, dir, "running", "ordinary")
	waitPriorityFile(t, dir, "running.started")
	priorityProcess(t, dir, "normal", "ordinary")
	waitPriorityFile(t, dir, "normal.joined")
	priorityProcess(t, dir, "urgent", "priority")
	waitPriorityFile(t, dir, "urgent.joined")
	releasePriority(t, dir, "running")
	waitPriorityFile(t, dir, "urgent.started")
	ensureNotStarted(t, dir, "normal")
	releasePriority(t, dir, "urgent")
	waitPriorityFile(t, dir, "normal.started")
	releasePriority(t, dir, "normal")
}

func TestPriorityAlternatesWithOrdinaryAcrossProcesses(t *testing.T) {
	dir := priorityFixture(t)
	priorityProcess(t, dir, "running", "ordinary")
	waitPriorityFile(t, dir, "running.started")
	priorityProcess(t, dir, "normal", "ordinary")
	waitPriorityFile(t, dir, "normal.joined")
	for _, id := range []string{"urgent1", "urgent2"} {
		priorityProcess(t, dir, id, "priority")
		waitPriorityFile(t, dir, id+".joined")
	}
	releasePriority(t, dir, "running")
	waitPriorityFile(t, dir, "urgent1.started")
	ensureNotStarted(t, dir, "normal")
	ensureNotStarted(t, dir, "urgent2")
	releasePriority(t, dir, "urgent1")
	waitPriorityFile(t, dir, "normal.started")
	ensureNotStarted(t, dir, "urgent2")
	releasePriority(t, dir, "normal")
	waitPriorityFile(t, dir, "urgent2.started")
	releasePriority(t, dir, "urgent2")
}

func TestPriorityFairnessAcrossTwoLanes(t *testing.T) {
	dir := priorityFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "two-lanes"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"running1", "running2"} {
		priorityProcess(t, dir, id, "ordinary")
		waitPriorityFile(t, dir, id+".started")
	}
	priorityProcess(t, dir, "normal", "ordinary")
	waitPriorityFile(t, dir, "normal.joined")
	for _, id := range []string{"urgent1", "urgent2"} {
		priorityProcess(t, dir, id, "priority")
		waitPriorityFile(t, dir, id+".joined")
	}
	releasePriority(t, dir, "running1")
	waitPriorityFile(t, dir, "urgent1.started")
	ensureNotStarted(t, dir, "normal")
	ensureNotStarted(t, dir, "urgent2")
	releasePriority(t, dir, "running2")
	waitPriorityFile(t, dir, "normal.started")
	ensureNotStarted(t, dir, "urgent2")
	releasePriority(t, dir, "normal")
	waitPriorityFile(t, dir, "urgent2.started")
	releasePriority(t, dir, "urgent1")
	releasePriority(t, dir, "urgent2")
}

func TestPriorityRefusesAVisibleLegacyWaiterAcrossProcesses(t *testing.T) {
	dir := priorityFixture(t)
	priorityProcess(t, dir, "running", "ordinary")
	waitPriorityFile(t, dir, "running.started")
	priorityProcess(t, dir, "legacy", "legacy")
	waitPriorityFile(t, dir, "legacy.joined")
	priorityProcess(t, dir, "urgent", "denied-priority")
	waitPriorityFile(t, dir, "urgent.refused")
	releasePriority(t, dir, "running")
	waitPriorityFile(t, dir, "legacy.started")
	releasePriority(t, dir, "legacy")
}

func TestPriorityRefusesLegacyWaiterThatJoinsAfterApproval(t *testing.T) {
	dir := priorityFixture(t)
	priorityProcess(t, dir, "running", "ordinary")
	waitPriorityFile(t, dir, "running.started")
	priorityProcess(t, dir, "urgent", "priority-legacy")
	waitPriorityFile(t, dir, "urgent.joined")
	priorityProcess(t, dir, "legacy", "legacy")
	waitPriorityFile(t, dir, "legacy.joined")
	waitPriorityFile(t, dir, "urgent.refused")
	releasePriority(t, dir, "running")
	waitPriorityFile(t, dir, "legacy.started")
	releasePriority(t, dir, "legacy")
}

func TestRevokingPriorityDoesNotStopOrdinaryWaiters(t *testing.T) {
	dir := priorityFixture(t)
	priorityProcess(t, dir, "running", "ordinary")
	waitPriorityFile(t, dir, "running.started")
	priorityProcess(t, dir, "urgent", "priority-policy")
	waitPriorityFile(t, dir, "urgent.joined")
	priorityProcess(t, dir, "normal", "ordinary")
	waitPriorityFile(t, dir, "normal.joined")
	if err := os.Remove(filepath.Join(dir, "signers")); err != nil {
		t.Fatal(err)
	}
	waitPriorityFile(t, dir, "urgent.refused")
	releasePriority(t, dir, "running")
	waitPriorityFile(t, dir, "normal.started")
	releasePriority(t, dir, "normal")
}

func TestOrdinaryJoinDoesNotAdvertiseUnavailablePolicy(t *testing.T) {
	dir := priorityFixture(t)
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	if err := os.Remove(policy.PolicyPath); err != nil {
		t.Fatal(err)
	}
	seat, err := queue.JoinContext(context.Background(), Commanding(dir, "ordinary"))
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if seat.ticket.protocol != 0 || seat.queue.priority != nil {
		t.Fatal("ordinary waiter falsely advertised priority support")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := seat.Wait(ctx, func(Standing) {}); err != nil {
		t.Fatal(err)
	}
}

func TestWaitingOrdinaryDemotesAfterPolicyRevocation(t *testing.T) {
	dir := priorityFixture(t)
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	running, err := queue.Join(Commanding(dir, "running"))
	if err != nil {
		t.Fatal(err)
	}
	defer running.Leave(false)
	if err := running.Wait(context.Background(), func(Standing) {}); err != nil {
		t.Fatal(err)
	}
	waiter, err := queue.Join(Commanding(dir, "normal"))
	if err != nil {
		t.Fatal(err)
	}
	defer waiter.Leave(false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- waiter.Wait(ctx, func(Standing) {}) }()
	if err := os.Remove(policy.PolicyPath); err != nil {
		cancel()
		t.Fatal(err)
	}
	until := time.Now().Add(5 * time.Second)
	demoted := false
	for time.Now().Before(until) {
		standing, err := queue.stand("")
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		for _, run := range standing.ahead {
			if run.name == waiter.ticket.name && run.protocol == 0 {
				demoted = true
			}
		}
		if demoted {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("wait: %v", err)
	}
	if !demoted {
		t.Fatal("waiting ticket still advertised revoked policy")
	}
}

func TestPolicyChangeBeforeJoinRefusesApproval(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run", "exact"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(policy.PolicyPath, []byte("bad policy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reservation.Join(context.Background(), signature); err == nil {
		t.Fatal("revoked approval was accepted")
	}
}

func TestPriorityRejectsVerifierThatDiffersFromMachinePolicy(t *testing.T) {
	dir := priorityFixture(t)
	policy := testPriorityPolicy(t, dir)
	otherDir := priorityFixture(t)
	policy.Signers = filepath.Join(otherDir, "signers")
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	if _, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run"})); err == nil {
		t.Fatal("untrusted verifier was accepted")
	}
}

func TestPriorityApprovalCannotBeReplayed(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run", "exact"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	seat, err := reservation.Join(context.Background(), signature)
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if _, err := reservation.Join(context.Background(), signature); err == nil {
		t.Fatal("replayed priority approval was accepted")
	}
}

func TestPriorityBoardLabelsRequestsWithoutClaimingApproval(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(testPriorityPolicy(t, dir))
	reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	seat, err := reservation.Join(context.Background(), signature)
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	standing, err := queue.Look()
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(standing.Board(), "\n")
	if !strings.Contains(said, "priority requested") || !strings.Contains(said, "waiting list is in join order") || strings.Contains(said, "priority approved") {
		t.Fatalf("board did not describe priority honestly: %s", said)
	}
}

func TestPriorityApprovalRejectsChangedArgv(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run", "exact"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	reservation.run.argv[1] = "different"
	if _, err := reservation.Join(context.Background(), signature); err == nil {
		t.Fatal("changed command was accepted")
	}
}

func TestPriorityVerificationCacheTracksTrustChanges(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run", "exact"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	seat, err := reservation.Join(context.Background(), signature)
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if ok, _, err := queue.checkedPriority(context.Background(), seat.ticket); !ok || err != nil {
		t.Fatalf("first verification: %v %v", ok, err)
	}
	other := filepath.Join(dir, "other")
	gen := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", other)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("test key: %v: %s", err, out)
	}
	public, err := os.ReadFile(other + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(policy.Signers, append([]byte("test "), public...), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, _, err := queue.checkedPriority(context.Background(), seat.ticket); ok || err == nil {
		t.Fatalf("stale trust cache accepted: %v %v", ok, err)
	}
}

func TestPriorityFairnessStateRefusesLinksAndFIFOs(t *testing.T) {
	dir := t.TempDir()
	queue := At(dir, Machine())
	path := filepath.Join(dir, "priority-last")
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), path); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.lastWasPriority(); err == nil {
		t.Fatal("symlink was accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("fifo unavailable: %v", err)
	}
	if _, err := queue.lastWasPriority(); err == nil {
		t.Fatal("FIFO was accepted")
	}
}

func TestOrdinaryWorkIgnoresBadPriorityFairnessState(t *testing.T) {
	dir := priorityFixture(t)
	queueDir := filepath.Join(dir, "gpu")
	if err := os.MkdirAll(queueDir, 0o700); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(queueDir, "priority-last")
	if err := os.Symlink(filepath.Join(dir, "untouched"), state); err != nil {
		t.Fatal(err)
	}
	queue := At(queueDir, Machine()).AtMost(1).Prioritizing(testPriorityPolicy(t, dir))
	seat, err := queue.Join(Commanding(dir, "ordinary"))
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := seat.Wait(ctx, func(Standing) {}); err != nil {
		t.Fatalf("ordinary work blocked: %v", err)
	}
	info, err := os.Lstat(state)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("unrelated symlink changed: %v", err)
	}
}

func TestBadFairnessStateDoesNotAbortOrdinaryWithPriorityPending(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(testPriorityPolicy(t, dir))
	normal, err := queue.Join(Commanding(dir, "normal"))
	if err != nil {
		t.Fatal(err)
	}
	defer normal.Leave(false)
	reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	urgent, err := reservation.Join(context.Background(), signature)
	if err != nil {
		t.Fatal(err)
	}
	defer urgent.Leave(false)
	state := filepath.Join(dir, "gpu", "priority-last")
	if err := os.Symlink(filepath.Join(dir, "untouched"), state); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := normal.Wait(ctx, func(Standing) {}); err != nil {
		t.Fatalf("ordinary work blocked: %v", err)
	}
	if err := urgent.Wait(ctx, func(Standing) {}); err == nil {
		t.Fatal("priority accepted bad fairness state")
	}
}

func TestPriorityWaitingCancellationLetsOtherWorkRun(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	first, err := queue.Join(Commanding(dir, "first"))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Leave(false)
	if err := first.Wait(context.Background(), func(Standing) {}); err != nil {
		t.Fatal(err)
	}
	reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run", "exact"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	urgent, err := reservation.Join(context.Background(), signature)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- urgent.Wait(ctx, func(Standing) {}) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("wait: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation hung")
	}
	if err := urgent.Leave(false); err != nil {
		t.Fatal(err)
	}
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	next, err := queue.Join(Commanding(dir, "next"))
	if err != nil {
		t.Fatal(err)
	}
	defer next.Leave(false)
	ctx2, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	if err := next.Wait(ctx2, func(Standing) {}); err != nil {
		t.Fatalf("next job: %v", err)
	}
}

func TestPrioritySelectionChangesLeaveNoBlockedFlock(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(testPriorityPolicy(t, dir))
	running, err := queue.Join(Commanding(dir, "running"))
	if err != nil {
		t.Fatal(err)
	}
	defer running.Leave(false)
	if err := running.Wait(context.Background(), func(Standing) {}); err != nil {
		t.Fatal(err)
	}
	normal, err := queue.Join(Commanding(dir, "normal"))
	if err != nil {
		t.Fatal(err)
	}
	defer normal.Leave(false)
	normalCtx, cancelNormal := context.WithCancel(context.Background())
	normalDone := make(chan error, 1)
	go func() { normalDone <- normal.Wait(normalCtx, func(Standing) {}) }()
	for range 8 {
		reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run", "one"}))
		if err != nil {
			t.Fatal(err)
		}
		signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		urgent, err := reservation.Join(context.Background(), signature)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done, observed := make(chan error, 1), make(chan struct{}, 1)
		go func() {
			done <- urgent.Wait(ctx, func(Standing) {
				select {
				case observed <- struct{}{}:
				default:
				}
			})
		}()
		select {
		case <-observed:
		case <-time.After(3 * time.Second):
			cancel()
			t.Fatal("waiter did not inspect queue")
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("urgent wait: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("urgent cancellation hung")
		}
		if urgent.waking != nil {
			t.Fatal("priority wait created a blocked flock")
		}
		if err := urgent.Leave(false); err != nil {
			t.Fatal(err)
		}
	}
	cancelNormal()
	select {
	case err := <-normalDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("normal wait: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("normal cancellation hung")
	}
	if normal.waking != nil {
		t.Fatal("normal priority-aware waiter created a blocked flock")
	}
	if err := normal.Leave(false); err != nil {
		t.Fatal(err)
	}
	if err := running.Leave(false); err != nil {
		t.Fatal(err)
	}
	if held, err := queue.Held(filepath.Join(dir, "gpu", "lane-1")); err != nil || held {
		t.Fatalf("lane remained held after cancellation: %v %v", held, err)
	}
}

func TestOrdinaryJoinCancelsWhileAdmissionIsHeld(t *testing.T) {
	dir := priorityFixture(t)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(testPriorityPolicy(t, dir))
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- queue.withAdmission(context.Background(), func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	seat, err := queue.JoinContext(ctx, Commanding(dir, "ordinary"))
	close(release)
	if got := <-done; got != nil {
		t.Fatal(got)
	}
	if seat != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("join did not cancel: %v %v", seat, err)
	}
	standing, err := queue.stand("")
	if err != nil || len(standing.ahead) != 0 {
		t.Fatalf("canceled ticket remained: %+v %v", standing, err)
	}
}

func TestPriorityJoinCancelsWhileAdmissionIsHeld(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy := testPriorityPolicy(t, dir)
	queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
	reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- queue.withAdmission(context.Background(), func() error { close(held); <-release; return nil })
	}()
	<-held
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	seat, err := reservation.Join(ctx, signature)
	close(release)
	if got := <-done; got != nil {
		t.Fatal(got)
	}
	if seat != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("priority join: %v %v", seat, err)
	}
	if _, err := os.Stat(filepath.Join(policy.SpentDir, reservation.Request().Nonce)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled approval was consumed: %v", err)
	}
	standing, err := queue.stand("")
	if err != nil || len(standing.ahead) != 0 {
		t.Fatalf("canceled ticket remained: %+v %v", standing, err)
	}
}

func TestInvalidPriorityClaimDoesNotAbortOrdinaryWork(t *testing.T) {
	for _, bad := range []string{"claim", "signature", "marker"} {
		t.Run(bad, func(t *testing.T) {
			dir := priorityFixture(t)
			t.Setenv("SSH_AUTH_SOCK", "")
			policy := testPriorityPolicy(t, dir)
			queue := At(filepath.Join(dir, "gpu"), Machine()).AtMost(1).Prioritizing(policy)
			normal, err := queue.Join(Commanding(dir, "normal"))
			if err != nil {
				t.Fatal(err)
			}
			defer normal.Leave(false)
			reservation, err := queue.PreparePriority(PriorityCommanding(dir, []string{"run", "exact"}))
			if err != nil {
				t.Fatal(err)
			}
			signature, err := priority.Sign(context.Background(), reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			urgent, err := reservation.Join(context.Background(), signature)
			if err != nil {
				t.Fatal(err)
			}
			defer urgent.Leave(false)
			switch bad {
			case "claim":
				urgent.ticket.approval = "bad%"
			case "signature":
				urgent.ticket.signature = "bad%"
			case "marker":
				if err := os.Remove(filepath.Join(policy.SpentDir, reservation.Request().Nonce)); err != nil {
					t.Fatal(err)
				}
			}
			if err := urgent.say(); err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
			defer stop()
			if err := normal.Wait(ctx, func(Standing) {}); err != nil {
				t.Fatalf("ordinary waiter was blocked: %v", err)
			}
			if err := urgent.Wait(ctx, func(Standing) {}); err == nil {
				t.Fatal("invalid priority request was accepted")
			}
		})
	}
}
