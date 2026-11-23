package lanes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func closedFile(t *testing.T) *os.File {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "closed-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestWaitReportsBothQueueAndLaneReleaseFailure(t *testing.T) {
	dir := t.TempDir()
	block := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(block, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	seat := &Seat{queue: At(block, Machine()), lane: closedFile(t)}
	err := seat.Wait(context.Background(), func(Standing) {})
	if !errors.Is(err, syscall.ENOTDIR) || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("wait must report queue and lane close failures: %v", err)
	}
	if seat.lane != nil {
		t.Fatal("released lane is still attached to seat")
	}
}

func TestLeaveReportsLaneCloseFailureAndRemovesTicket(t *testing.T) {
	dir := t.TempDir()
	queue := At(dir, Machine())
	path := queue.path("ticket")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	seat := &Seat{queue: queue, file: file, lane: closedFile(t),
		ticket: ticket{name: "ticket"}}
	if err := seat.Leave(false); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("lane close failure not reported: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ticket remains after leave: %v", err)
	}
	if seat.lane != nil || seat.file != nil {
		t.Fatal("leave retained file handles")
	}
}

func TestGrabReportsLockAndCloseFailure(t *testing.T) {
	queue := At(t.TempDir(), Machine())
	result := make(chan grabbed, 1)
	queue.grab(closedFile(t), result)
	got := <-result
	if !errors.Is(got.err, syscall.EBADF) || !errors.Is(got.err, os.ErrClosed) {
		t.Fatalf("grab must report lock and close failures: %v", got.err)
	}
}

func TestAwaitReportsClosingFrontTicket(t *testing.T) {
	queue := At(t.TempDir(), Machine())
	result := make(chan grabbed, 1)
	result <- grabbed{file: closedFile(t)}
	seat := &Seat{queue: queue, waking: &waking{path: queue.path("front"), result: result}}
	err := seat.await(context.Background(), Standing{ahead: []ticket{{name: "front"}}})
	if !errors.Is(err, os.ErrClosed) {
		t.Fatalf("ticket close failure not reported: %v", err)
	}
	if seat.waking != nil || seat.lane != nil {
		t.Fatal("closed front ticket was kept")
	}
}
