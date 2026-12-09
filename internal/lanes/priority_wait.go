package lanes

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/janearc/game/internal/priority"
)

// priorityRecheck bounds the time a waiter can be asleep behind a ticket
// that is no longer selected. It also breaks cycles after the winner changes.
const priorityRecheck = 500 * time.Millisecond

// standingFor derives one waiter's view from the same full snapshot used
// to select admission, without a second scan of every ticket.
func standingFor(snapshot Standing, mine string) Standing {
	view := snapshot
	view.ahead = nil
	view.mine = false
	for _, run := range snapshot.ahead {
		if run.name == mine {
			view.mine = true
			break
		}
		view.ahead = append(view.ahead, run)
	}
	return view
}

// checkedPriority reports whether a waiting ticket carries a valid approval,
// and returns the request it decoded. A ticket with no approval is not an
// error. A wrong protocol, claim or signature is. A passing check is cached
// by a hash of all its inputs, but the nonce is still checked each time.
func (queue Queue) checkedPriority(ctx context.Context,
	run ticket) (bool, priority.Request, error) {
	var request priority.Request
	if run.approval == "" {
		return false, request, nil
	}
	if run.protocol != priorityProtocol {
		return false, request, errors.New("invalid priority protocol")
	}
	body, err := base64.RawStdEncoding.DecodeString(run.approval)
	if err != nil || len(body) > 4096 {
		return false, request, errors.New("invalid priority claim")
	}
	if err := json.Unmarshal(body, &request); err != nil {
		return false, request, err
	}
	signature, err := base64.RawStdEncoding.DecodeString(run.signature)
	if err != nil || len(signature) > 16*1024 {
		return false, request, errors.New("invalid priority signature")
	}
	digest, err := ticketDigest(queue.kind(), run)
	if err != nil {
		return false, request, err
	}
	identity, err := queue.identity()
	if err != nil {
		return false, request, err
	}
	p := queue.priority
	policy, err := os.ReadFile(p.Signers)
	if err != nil {
		return false, request, err
	}
	hash := sha256.New()
	for _, part := range [][]byte{body, signature, policy, []byte(identity),
		[]byte(queue.kind()), []byte(run.name), []byte(digest),
		[]byte(p.Principal)} {
		hash.Write(part)
		hash.Write([]byte{0})
	}
	cacheKey := hex.EncodeToString(hash.Sum(nil))
	p.mu.Lock()
	cached := p.verified[cacheKey]
	p.mu.Unlock()
	if cached {
		matched, err := priority.ConsumedFor(p.SpentDir, request, run.name)
		return matched, request, err
	}
	if err := priority.VerifyQueued(ctx, request, signature, identity,
		queue.kind(), request.Ticket, run.name, digest, p.Signers,
		p.Principal, p.SpentDir); err != nil {
		return false, request, err
	}
	p.mu.Lock()
	if p.verified == nil {
		p.verified = make(map[string]bool)
	}
	p.verified[cacheKey] = true
	p.mu.Unlock()
	return true, request, nil
}

// lastWasPriority reports whether the last ticket admitted from this queue was
// a priority one, as its priority-last file says. A missing file means no. The
// file is opened without following links, must be regular, and must hold yes
// or no and a newline, or it is an error.
func (queue Queue) lastWasPriority() (bool, error) {
	file, err := os.OpenFile(filepath.Join(queue.dir, "priority-last"),
		os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("priority fairness state is not a regular file")
	}
	body, err := io.ReadAll(io.LimitReader(file, 5))
	if err != nil {
		return false, err
	}
	if string(body) != "yes\n" && string(body) != "no\n" {
		return false, errors.New("invalid priority fairness state")
	}
	return string(body) == "yes\n", nil
}

// rememberPriority records in priority-last whether the ticket just admitted
// was a priority one, for lastWasPriority. It renames a temporary file over
// the old one, so a reader never sees half a write, and it refuses to replace
// anything that is not a regular file.
func (queue Queue) rememberPriority(was bool) error {
	path := filepath.Join(queue.dir, "priority-last")
	info, statErr := os.Lstat(path)
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if statErr == nil && !info.Mode().IsRegular() {
		return errors.New("priority fairness state is not a regular file")
	}
	out, err := os.CreateTemp(queue.dir, ".priority-last-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	word := "no\n"
	if was {
		word = "yes\n"
	}
	_, err = out.WriteString(word)
	err = errors.Join(err, out.Close())
	if err != nil {
		return err
	}
	return os.Rename(out.Name(), path)
}

// priorityChoice rechecks every waiting ticket against the shared policy.
// Invalid claims never grant priority. A priority requester refuses a visible
// old waiter; ordinary waiters fall back to FIFO and continue to run.
func (seat *Seat) priorityChoice(ctx context.Context,
	standing Standing) (priority.Waiting, priority.Request, error) {
	var waiting []priority.Waiting
	var mine priority.Request
	legacy, granted := false, false
	var policyErr error
	for _, run := range standing.ahead {
		if run.approval != "" {
			policyErr = seat.queue.priority.live()
			break
		}
	}
	if policyErr != nil && seat.ticket.approval != "" {
		return priority.Waiting{}, mine, policyErr
	}
	for _, run := range standing.ahead {
		if err := ctx.Err(); err != nil {
			return priority.Waiting{}, mine, err
		}
		var approved bool
		var request priority.Request
		if policyErr == nil {
			var err error
			approved, request, err = seat.queue.checkedPriority(ctx, run)
			if err != nil && run.name == seat.ticket.name {
				return priority.Waiting{}, mine, err
			}
			if err := ctx.Err(); err != nil {
				return priority.Waiting{}, mine, err
			}
		}
		if run.name == seat.ticket.name {
			mine = request
		}
		if run.protocol != priorityProtocol {
			legacy = true
		}
		if approved {
			granted = true
		}
		waiting = append(waiting, priority.Waiting{
			Ticket: run.name, Protocol: run.protocol, Approved: approved})
	}
	if legacy && granted {
		if seat.ticket.approval != "" {
			return priority.Waiting{}, mine, errors.New(
				"priority requires waiting Games " +
					"that support the priority protocol")
		}
		for i := range waiting {
			waiting[i].Approved = false
		}
		granted = false
	}
	last := false
	if granted {
		var err error
		last, err = seat.queue.lastWasPriority()
		if err != nil {
			if seat.ticket.approval != "" {
				return priority.Waiting{}, mine, err
			}
			for i := range waiting {
				waiting[i].Approved = false
			}
			last = false
		}
	}
	choice, err := priority.Select(waiting, last)
	return choice, mine, err
}

// waitPriority serializes each snapshot and admission. Load measurements
// happen outside the lock and their result is rechecked before using a lane.
func (seat *Seat) waitPriority(ctx context.Context, tell func(Standing)) error {
	began := seat.queue.now()
	lastTell := began.Add(-retellEvery)
	told, measured := false, false
	for {
		var standing Standing
		var selected string
		var started bool
		var selectedPriority bool
		var request priority.Request
		err := seat.queue.withAdmission(ctx, func() error {
			if seat.ticket.approval == "" &&
				seat.ticket.protocol == priorityProtocol &&
				seat.queue.priority.live() != nil {
				seat.ticket.protocol = 0
				if err := seat.say(); err != nil {
					return err
				}
			}
			snapshot, err := seat.queue.stand("")
			if err != nil {
				return err
			}
			standing = standingFor(snapshot, seat.ticket.name)
			if !standing.mine {
				return errors.New("priority queue ticket disappeared")
			}
			choice, mine, err := seat.priorityChoice(ctx, snapshot)
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			selected, selectedPriority, request = choice.Ticket, choice.Approved, mine
			if selected == seat.ticket.name {
				standing.ahead = nil
			} else {
				found := false
				for _, run := range standing.ahead {
					if run.name == selected {
						found = true
						break
					}
				}
				if !found {
					for _, run := range snapshot.ahead {
						if run.name == selected {
							standing.ahead = append(standing.ahead, run)
							break
						}
					}
				}
			}
			if selected != seat.ticket.name {
				measured = false
				return seat.release()
			}
			if seat.lane == nil {
				lanes := standing.lanes
				if measured {
					lanes = standing.most
				}
				if _, err := seat.take(lanes); err != nil {
					return err
				}
			}
			if seat.lane == nil {
				return nil
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if selectedPriority {
				spent := seat.queue.priority.SpentDir
				if err := priority.MarkStarted(spent, request,
					seat.ticket.name); err != nil {
					return err
				}
			}
			remembered := seat.queue.rememberPriority(selectedPriority)
			if remembered != nil && selectedPriority {
				return remembered
			}
			seat.waited = seat.queue.now().Sub(began)
			seat.ticket.started = seat.queue.now()
			if err := seat.say(); err != nil {
				return err
			}
			started = true
			return nil
		})
		if err != nil {
			return err
		}
		if started {
			seat.abandon()
			if told || measured {
				standing.taken, standing.waited = true, seat.waited
				seat.hush(&standing)
				tell(standing)
			}
			return nil
		}
		if selected == seat.ticket.name && standing.mayOpen() && !measured {
			freed, err := seat.measureRoom(ctx, &standing)
			if err != nil {
				return err
			}
			measured = standing.opened
			if measured || freed {
				continue
			}
		}
		if !told || seat.queue.now().Sub(lastTell) >= retellEvery {
			seat.hush(&standing)
			tell(standing)
			told = true
			lastTell = seat.queue.now()
		}
		if err := seat.awaitPriority(ctx); err != nil {
			return err
		}
	}
}

// measureRoom measures the machine for another lane for a priority waiter.
// It takes no lane while it measures, for a lane is taken only under the
// admission lock: a lane kept open that comes free ends the measure, and
// the waiter looks again at once. It says whether that was so.
func (seat *Seat) measureRoom(ctx context.Context, standing *Standing) (bool,
	error) {
	return seat.queue.measure(ctx, standing, func() (bool, error) {
		return seat.free(standing.lanes)
	})
}

// Priority waiters use bounded rechecks and nonblocking claims under the
// admission lock. No abandoned blocking flock can later hold a lane.
func (seat *Seat) awaitPriority(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-seat.queue.system.After(priorityRecheck):
		return nil
	}
}
