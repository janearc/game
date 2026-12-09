package lanes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/janearc/game/internal/priority"
)

const priorityProtocol = priority.Protocol

// PriorityPolicy is shared machine policy, never data from a request. All
// participants in one queue must use the same trusted signer and principal.
type PriorityPolicy struct {
	Signers           string
	Principal         string
	SpentDir          string
	PolicyPath        string
	PolicyFingerprint string
	mu                sync.Mutex
	verified          map[string]bool
}

// live checks that the machine's policy has not been revoked or replaced
// since this process prepared its trusted signer snapshot.
func (policy *PriorityPolicy) live() error {
	if policy.PolicyPath == "" || policy.PolicyFingerprint == "" {
		return errors.New("priority machine policy is incomplete")
	}
	current, err := priority.ReadPolicy(policy.PolicyPath)
	if err != nil {
		return fmt.Errorf("priority policy is unavailable: %w", err)
	}
	if current.Fingerprint() != policy.PolicyFingerprint {
		return errors.New("priority machine policy changed")
	}
	snapshot, err := priority.ReadPolicy(policy.Signers)
	if err != nil {
		return fmt.Errorf("priority verifier is unavailable: %w", err)
	}
	if snapshot.Principal() != policy.Principal ||
		snapshot.Fingerprint() != current.Fingerprint() {
		return errors.New("priority verifier does not match machine policy")
	}
	return nil
}

// Prioritizing enables the cooperative priority protocol for this queue.
// Older Game processes do not take its admission lock and cannot be fenced.
func (queue Queue) Prioritizing(policy *PriorityPolicy) Queue {
	queue.priority = policy
	return queue
}

// withAdmission runs fn while holding the admission lock of the queue's
// folder. Priority joins and the choice of the next ticket take it, so they
// do not interleave.
func (queue Queue) withAdmission(ctx context.Context, fn func() error) error {
	return priority.WithAdmissionLock(ctx, queue.dir, fn)
}

// PriorityReservation binds a possible approval to one immutable run. It
// holds no lane or admission lock while the operator approves it.
type PriorityReservation struct {
	queue   Queue
	run     Run
	request priority.Request
}

// PreparePriority makes the exact claim the operator will sign. The random
// ticket ID is independent of its eventual FIFO filename: approval latency
// cannot backdate a queue join.
func (queue Queue) PreparePriority(run Run) (*PriorityReservation, error) {
	if queue.priority == nil {
		return nil, errors.New("priority policy is not configured")
	}
	if err := queue.priority.live(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(queue.dir, folderMode); err != nil {
		return nil, err
	}
	identity, err := queue.identity()
	if err != nil {
		return nil, err
	}
	var id [32]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	run.dir, err = filepath.Abs(run.dir)
	if err != nil {
		return nil, err
	}
	digest, _, err := priority.Describe(queue.kind(), run.dir, run.argv)
	if err != nil {
		return nil, err
	}
	request, err := priority.New(identity, queue.kind(),
		hex.EncodeToString(id[:]), digest, queue.now())
	if err != nil {
		return nil, err
	}
	return &PriorityReservation{queue: queue, run: run, request: request}, nil
}

// Request is the immutable approval challenge.
func (reservation *PriorityReservation) Request() priority.Request {
	return reservation.request
}

// identity names the queue by the SHA-256 of its folder's absolute path, with
// symbolic links resolved, written in hex. A request binds to it, so an
// approval for one queue cannot be used in another.
func (queue Queue) identity() (string, error) {
	path, err := filepath.EvalSymlinks(queue.dir)
	if err != nil {
		return "", err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:]), nil
}

// ticketDigest returns the digest an approval of the ticket's run must carry.
// It decodes the ticket's command, a base64 list of arguments in JSON, and
// gives it with the directory to priority.Describe.
func ticketDigest(lane string, run ticket) (string, error) {
	encoded, err := base64.RawStdEncoding.DecodeString(run.argv)
	if err != nil {
		return "", err
	}
	var args []string
	if err := json.Unmarshal(encoded, &args); err != nil {
		return "", err
	}
	digest, _, err := priority.Describe(lane, run.dir, args)
	return digest, err
}

// Join verifies and consumes the signed request, then publishes its ticket
// under the same admission lock. A failure burns a consumed nonce.
func (reservation *PriorityReservation) Join(ctx context.Context,
	signature []byte) (*Seat, error) {
	queue := reservation.queue
	var seat *Seat
	err := queue.withAdmission(ctx, func() error {
		var err error
		seat, err = reservation.publish(ctx, signature)
		return err
	})
	return seat, err
}

// publish is the body of Join, run under the admission lock. It checks the
// policy is still live and that no waiting Game lacks the priority protocol,
// then writes the ticket with its approval and signature, verifies and
// consumes the request, and links the ticket into the line.
//
// A joining file that does not become the seat's is closed on the way out,
// and a failure to close it is said with the failure that sent it there.
func (reservation *PriorityReservation) publish(
	ctx context.Context, signature []byte,
) (seat *Seat, err error) {
	queue := reservation.queue
	if err := queue.priority.live(); err != nil {
		return nil, err
	}
	standing, err := queue.stand("")
	if err != nil {
		return nil, err
	}
	for _, run := range standing.ahead {
		if run.protocol != priorityProtocol {
			return nil, errors.New("priority requires waiting Games " +
				"that support the priority protocol")
		}
	}
	joining, err := os.CreateTemp(queue.dir, joiningLead+"*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(joining.Name())
	defer func() {
		if err != nil {
			err = errors.Join(err, joining.Close())
		}
	}()
	if err := queue.lock(joining, syscall.LOCK_NB); err != nil {
		return nil, err
	}
	run := reservation.run
	joined := queue.now()
	entry := fmt.Sprintf("%020d-%d-%s", joined.UnixNano(), queue.pid,
		reservation.request.Ticket[:16])
	encoded, err := reservation.request.Bytes()
	if err != nil {
		return nil, err
	}
	argv, err := json.Marshal(run.argv)
	if err != nil {
		return nil, err
	}
	seat = &Seat{queue: queue, file: joining, ticket: ticket{name: entry,
		dir: run.dir, command: run.command, pid: queue.pid, workers: run.workers,
		bench: run.bench, joined: joined, protocol: priorityProtocol,
		approval:  base64.RawStdEncoding.EncodeToString(encoded),
		signature: base64.RawStdEncoding.EncodeToString(signature),
		argv:      base64.RawStdEncoding.EncodeToString(argv)}}
	if err := seat.say(); err != nil {
		return nil, err
	}
	p := queue.priority
	identity, err := queue.identity()
	if err != nil {
		return nil, err
	}
	digest, err := ticketDigest(queue.kind(), seat.ticket)
	if err != nil {
		return nil, err
	}
	err = priority.VerifyAndConsume(ctx, reservation.request, signature,
		identity, queue.kind(), reservation.request.Ticket, entry,
		digest, p.Signers, p.Principal, p.SpentDir, queue.now)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = os.Link(joining.Name(), queue.path(entry))
	}
	if err == nil && ctx.Err() != nil {
		err = errors.Join(ctx.Err(), os.Remove(queue.path(entry)))
	}
	if err != nil {
		return nil, err
	}
	return seat, nil
}
