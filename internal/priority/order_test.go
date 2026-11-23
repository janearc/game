package priority

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSelectionJumpsWaitingJobsButDoesNotStarveThem(t *testing.T) {
	waiting := []Waiting{
		{Ticket: "0001", Protocol: Protocol},
		{Ticket: "0002", Protocol: Protocol},
		{Ticket: "0003", Protocol: Protocol, Approved: true},
		{Ticket: "0004", Protocol: Protocol, Approved: true},
	}
	for _, step := range []struct {
		last bool
		want string
	}{{false, "0003"}, {true, "0001"}, {false, "0004"}, {true, "0002"}} {
		picked, err := Select(waiting, step.last)
		if err != nil || picked.Ticket != step.want {
			t.Fatalf("selected %+v, %v; want %s", picked, err, step.want)
		}
		for i, item := range waiting {
			if item.Ticket == picked.Ticket {
				waiting = append(waiting[:i], waiting[i+1:]...)
				break
			}
		}
	}
}

func TestPriorityRefusesAVisibleOldWaiter(t *testing.T) {
	waiting := []Waiting{{Ticket: "0001"},
		{Ticket: "0002", Protocol: Protocol, Approved: true}}
	if _, err := Select(waiting, false); err == nil ||
		!strings.Contains(err.Error(), "all waiting games") {
		t.Fatalf("old waiter was not refused: %v", err)
	}
	waiting[1].Approved = false
	picked, err := Select(waiting, false)
	if err != nil || picked.Ticket != "0001" {
		t.Fatalf("ordinary mixed queue: %+v %v", picked, err)
	}
}

func TestSelectionRefusesDuplicateTickets(t *testing.T) {
	waiting := []Waiting{{Ticket: "0001", Protocol: Protocol},
		{Ticket: "0001", Protocol: Protocol, Approved: true}}
	if _, err := Select(waiting, false); err == nil {
		t.Fatal("duplicate ticket passed")
	}
}

func TestWaitingForAdmissionCanBeCancelled(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	err := WithAdmissionLock(context.Background(), dir, func() error {
		cancel()
		return WithAdmissionLock(ctx, dir, func() error {
			t.Error("cancelled waiter took the lock")
			return nil
		})
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled waiter: %v", err)
	}
}

func TestAdmissionLockDoesNotFollowSymlinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "priority-admission.lock")
	if err := os.Symlink(filepath.Join(dir, "target"), path); err != nil {
		t.Fatal(err)
	}
	if err := WithAdmissionLock(context.Background(), dir, func() error {
		t.Error("a symlink was used as an admission lock")
		return nil
	}); err == nil {
		t.Fatal("a symlink admission lock passed")
	}
}

func TestWaitingAdmissionRechecksTheQueueUnderTheLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "queue.json")
	write := func(waiting []Waiting) error {
		body, err := json.Marshal(waiting)
		if err != nil {
			return err
		}
		return os.WriteFile(path, body, 0o600)
	}
	if err := write([]Waiting{{Ticket: "0001", Protocol: Protocol}}); err != nil {
		t.Fatal(err)
	}
	started, selected := make(chan struct{}), make(chan string, 1)
	err := WithAdmissionLock(context.Background(), dir, func() error {
		go func() {
			close(started)
			err := WithAdmissionLock(context.Background(), dir, func() error {
				body, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				var waiting []Waiting
				if err := json.Unmarshal(body, &waiting); err != nil {
					return err
				}
				picked, err := Select(waiting, false)
				if err == nil {
					selected <- picked.Ticket
				}
				return err
			})
			if err != nil {
				selected <- "error: " + err.Error()
			}
		}()
		<-started
		return write([]Waiting{{Ticket: "0001", Protocol: Protocol},
			{Ticket: "0002", Protocol: Protocol, Approved: true}})
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case picked := <-selected:
		if picked != "0002" {
			t.Fatalf("selected %s after priority arrived", picked)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waiting admission did not finish")
	}
}

func TestAdmissionLockChild(t *testing.T) {
	dir := os.Getenv("GAME_PRIORITY_LOCK_CHILD")
	if dir == "" {
		return
	}
	err := WithAdmissionLock(context.Background(), dir, func() error {
		marker := filepath.Join(dir, "inside")
		file, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		file.Close()
		time.Sleep(20 * time.Millisecond)
		return os.Remove(marker)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionLockSerializesIndependentProcesses(t *testing.T) {
	dir := t.TempDir()
	var group sync.WaitGroup
	results := make(chan string, 8)
	for range 8 {
		group.Go(func() {
			child := exec.Command(os.Args[0], "-test.run=^TestAdmissionLockChild$")
			child.Env = append(os.Environ(), "GAME_PRIORITY_LOCK_CHILD="+dir)
			out, err := child.CombinedOutput()
			if err != nil {
				results <- string(out)
			}
		})
	}
	group.Wait()
	close(results)
	for result := range results {
		t.Fatalf("admission lock failed: %s", result)
	}
}
