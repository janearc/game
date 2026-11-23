package lanes

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWaitersObservesLiveTicketsWithoutMutation(t *testing.T) {
	dir := t.TempDir()
	q := At(dir, Machine()).AtMost(1)
	n, err := q.Waiters()
	if err != nil || n != 0 {
		t.Fatalf("empty: %d %v", n, err)
	}
	first, err := q.Join(Of(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Leave(false)
	if err = first.Wait(context.Background(), func(Standing) {}); err != nil {
		t.Fatal(err)
	}
	n, err = q.Waiters()
	if err != nil || n != 0 {
		t.Fatalf("running owner: %d %v", n, err)
	}
	second, err := q.Join(Of(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Leave(false)
	n, err = q.Waiters()
	if err != nil || n != 1 {
		t.Fatalf("waiting ticket: %d %v", n, err)
	}
	dead := filepath.Join(dir, "00000000000000000000-1.ticket")
	if err = os.WriteFile(dead, []byte("dead"), 0600); err != nil {
		t.Fatal(err)
	}
	n, err = q.Waiters()
	if err != nil || n != 1 {
		t.Fatalf("dead ticket: %d %v", n, err)
	}
	if _, err = os.Stat(dead); err != nil {
		t.Fatalf("observation deleted dead ticket: %v", err)
	}
}
func TestWaitersTreatsAmbiguousEntriesAsUnknown(t *testing.T) {
	dir := t.TempDir()
	q := At(dir, Machine())
	p := filepath.Join(dir, "joining-test")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, err = q.Waiters(); err == nil {
		t.Fatal("live joining entry was not unknown")
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if n, err := q.Waiters(); err != nil || n != 0 {
		t.Fatalf("dead joining entry: %d %v", n, err)
	}
	if err = os.Symlink(p, filepath.Join(dir, "00000000000000000000-2.ticket")); err != nil {
		t.Fatal(err)
	}
	if _, err = q.Waiters(); err == nil {
		t.Fatal("ambiguous ticket symlink was not unknown")
	}
}
func TestWaitersReturnsErrorForUnreadableQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := At(path, Machine()).Waiters(); err == nil {
		t.Fatal("invalid queue reported none")
	}
}
