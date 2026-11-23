package lanes

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestHandoffKeepsTicketAndLaneUntilReceiverCloses(t *testing.T) {
	dir := t.TempDir()
	q := At(dir, Machine()).AtMost(1)
	seat, err := q.Join(Of(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err = seat.Wait(context.Background(), func(Standing) {}); err != nil {
		t.Fatal(err)
	}
	ticket, lane, err := seat.HandoffFiles()
	if err != nil {
		t.Fatal(err)
	}
	ticketFD, err := syscall.Dup(int(ticket.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	laneFD, err := syscall.Dup(int(lane.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	otherTicket := os.NewFile(uintptr(ticketFD), "receiver-ticket")
	defer otherTicket.Close()
	otherLane := os.NewFile(uintptr(laneFD), "receiver-lane")
	defer otherLane.Close()
	path := seat.queue.path(seat.ticket.name)
	if err = seat.Relinquish(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatalf("ticket disappeared: %v", err)
	}
	f, err := os.Open(filepath.Join(dir, "lane-1"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != syscall.EWOULDBLOCK {
		t.Fatalf("receiver lost lane: %v", err)
	}
	if err = otherLane.Close(); err != nil {
		t.Fatal(err)
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("lane remained locked: %v", err)
	}
	if err = otherTicket.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = q.Look(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("dead ticket not cleared: %v", err)
	}
}
func TestHandoffRequiresHeldLane(t *testing.T) {
	q := At(t.TempDir(), Machine())
	s, err := q.Join(Of("test"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Leave(false)
	if _, _, err = s.HandoffFiles(); err == nil {
		t.Fatal("handed off before acquiring lane")
	}
}
