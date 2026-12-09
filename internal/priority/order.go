package priority

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Protocol is the ticket protocol that participates in priority admission.
const Protocol = 1

// Waiting is a live, not-yet-started ticket from a locked queue snapshot.
// Approved must mean the queue verified and consumed the ticket's approval;
// the ticket's own claim is not enough.
type Waiting struct {
	Ticket   string
	Protocol int
	Approved bool
}

// Select chooses the next waiting ticket. Tickets sort in FIFO order by their
// queue-assigned name. At most one priority ticket passes a waiting ordinary
// ticket before an ordinary ticket must be admitted.
//
// The caller must rescan and call Select while holding the admission lock,
// immediately before taking a lane. lastPriority is the previous admission,
// persisted under that lock.
//
// If priority is requested while a visible waiter uses an older protocol, it
// is refused: that process cannot be relied on to honor the new ordering. An
// older process can still join after this check, so this is cooperative, not
// an enforcement boundary against older binaries or same-user writers.
func Select(waiting []Waiting, lastPriority bool) (Waiting, error) {
	var ordinary, approved *Waiting
	seen := make(map[string]bool, len(waiting))
	old := false
	for _, run := range waiting {
		if !validTicket(run.Ticket) || seen[run.Ticket] {
			return Waiting{}, errors.New("invalid or duplicate queue ticket")
		}
		seen[run.Ticket] = true
		if run.Protocol != Protocol {
			old = true
		}
		if run.Approved {
			if approved == nil || run.Ticket < approved.Ticket {
				copy := run
				approved = &copy
			}
		} else if ordinary == nil || run.Ticket < ordinary.Ticket {
			copy := run
			ordinary = &copy
		}
	}
	if approved != nil && old {
		return Waiting{}, errors.New(
			"priority needs all waiting games to support it")
	}
	if ordinary != nil && (approved == nil || lastPriority) {
		return *ordinary, nil
	}
	if approved != nil {
		return *approved, nil
	}
	return Waiting{}, errors.New("no waiting ticket")
}

// WithAdmissionLock serializes queue snapshots and lane claims across
// cooperating processes. Callers must not hold it while running a job or
// measuring machine load. An old Game does not take this lock.
func WithAdmissionLock(ctx context.Context, dir string,
	decide func() error) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "priority-admission.lock")
	file, err := os.OpenFile(path,
		os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("priority admission lock is not a regular file")
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EINTR) && !errors.Is(err, syscall.EWOULDBLOCK) {
			return fmt.Errorf("lock priority admission: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
	defer syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	if err := ctx.Err(); err != nil {
		return err
	}
	named, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(info, named) {
		return errors.New("priority admission lock changed while waiting")
	}
	return decide()
}
