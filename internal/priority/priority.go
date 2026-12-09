// Package priority verifies one-use approvals for a particular queued request.
// Queue admission must bind the approval to its actual ticket under the queue's
// admission lock. This package does not order or admit runs.
package priority

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Namespace separates a queue approval from a Git or build signature.
const Namespace = "game-priority"

// Lifetime bounds how long an unconsumed approval can be presented.
const Lifetime = 10 * time.Minute

// Request is the exact queue request a signer approves. Queue is the SHA-256
// of the queue's canonical identity; Digest is the SHA-256 of the caller's
// canonical job description. Ticket names the actual queue ticket. These
// fields should not contain the job's arguments or environment.
type Request struct {
	Version int    `json:"version"`
	Queue   string `json:"queue"`
	Lane    string `json:"lane"`
	Ticket  string `json:"ticket"`
	Digest  string `json:"digest"`
	Nonce   string `json:"nonce"`
	Issued  int64  `json:"issued"`
	Expires int64  `json:"expires"`
}

// New makes a fresh approval request. The queue chooses the ticket identity
// and hashes its canonical job description before asking for a signature.
func New(queue, lane, ticket, digest string, now time.Time) (Request, error) {
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Request{}, err
	}
	request := Request{Version: 1, Queue: queue, Lane: lane, Ticket: ticket,
		Digest: digest, Nonce: hex.EncodeToString(nonce[:]),
		Issued: now.Unix(), Expires: now.Add(Lifetime).Unix()}
	if err := request.valid(now); err != nil {
		return Request{}, err
	}
	return request, nil
}

// Bytes is the stable, exact message to sign with ssh-keygen -Y sign.
func (request Request) Bytes() ([]byte, error) {
	return json.Marshal(request)
}

// valid rejects malformed, future and expired requests before checking a key.
func (request Request) valid(now time.Time) error {
	if err := request.shape(); err != nil {
		return err
	}
	issued, expires := time.Unix(request.Issued, 0), time.Unix(request.Expires, 0)
	if now.Before(issued) || !now.Before(expires) {
		return errors.New("priority request is not within its approval lifetime")
	}
	return nil
}

// shape checks a request's fields without reading the clock: version 1, hex
// queue, digest and nonce, a known lane, a plain ticket name, and an expiry
// after the issue time by no more than Lifetime.
func (request Request) shape() error {
	if request.Version != 1 || !hexDigest(request.Queue) ||
		!validLane(request.Lane) ||
		!validTicket(request.Ticket) || !hexDigest(request.Digest) ||
		!hexDigest(request.Nonce) {
		return errors.New("invalid priority request")
	}
	issued, expires := time.Unix(request.Issued, 0), time.Unix(request.Expires, 0)
	if !expires.After(issued) || expires.Sub(issued) > Lifetime {
		return errors.New("priority request is not within its approval lifetime")
	}
	return nil
}

// validLane reports whether lane is one of the three a request can name.
func validLane(lane string) bool {
	return lane == "gpu" || lane == "tests" || lane == "mutants"
}

// validTicket reports whether ticket is a name of one to 128 letters, digits,
// hyphens and underscores, which is safe to use as a file name.
func validTicket(ticket string) bool {
	return ticket != "" && len(ticket) <= 128 &&
		strings.IndexFunc(ticket, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
				r >= '0' && r <= '9' || r == '-' || r == '_')
		}) < 0
}

// hexDigest reports whether text is 64 lower-case hex digits, the form of a
// SHA-256 sum.
func hexDigest(text string) bool {
	if len(text) != 64 || text != strings.ToLower(text) {
		return false
	}
	_, err := hex.DecodeString(text)
	return err == nil
}

// Verify checks a signature and its binding to an independently observed queue
// ticket. The trusted signers file and principal come from the queue manager,
// never from the request. Verification alone does not consume an approval.
func Verify(ctx context.Context, request Request, signature []byte,
	queue, lane, ticket, digest, signers, principal string, now time.Time) error {
	if err := request.valid(now); err != nil {
		return err
	}
	if request.Queue != queue || request.Lane != lane ||
		request.Ticket != ticket || request.Digest != digest {
		return errors.New("priority request does not match this queue ticket")
	}
	if signers == "" || principal == "" {
		return errors.New("priority trust must be configured")
	}
	return verify(ctx, request, signature, signers, principal)
}

// VerifyAndConsume checks a signature, then atomically consumes its nonce. The
// caller supplies fields from the actual queue and holds its admission lock.
// Spent markers must remain until replay is impossible. A failure after
// claiming a nonce deliberately burns it rather than granting approval twice.
func VerifyAndConsume(ctx context.Context, request Request, signature []byte,
	queue, lane, ticket, entry, digest, signers, principal, spentDir string,
	clock func() time.Time) error {
	if spentDir == "" {
		return errors.New("priority replay storage must be configured")
	}
	if clock == nil {
		return errors.New("priority clock must be configured")
	}
	if !validTicket(entry) {
		return errors.New("invalid published queue ticket")
	}
	if err := Verify(ctx, request, signature, queue, lane, ticket, digest,
		signers, principal, clock()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	now := clock()
	if err := request.valid(now); err != nil {
		return err
	}
	return consume(spentDir, request, entry, now)
}

// VerifyQueued checks a still-waiting ticket even after its initial approval
// window has passed. The marker says it entered the queue within that window.
//
// In a same-user queue, markers and trust files remain cooperatively protected;
// they are not an authorization boundary against another process with the
// same filesystem privileges.
func VerifyQueued(ctx context.Context, request Request, signature []byte,
	queue, lane, ticket, entry, digest, signers, principal,
	spentDir string) error {
	if err := request.shape(); err != nil {
		return err
	}
	if request.Queue != queue || request.Lane != lane ||
		request.Ticket != ticket || request.Digest != digest {
		return errors.New("priority request does not match this queue ticket")
	}
	if signers == "" || principal == "" || spentDir == "" {
		return errors.New("priority trust and replay storage must be configured")
	}
	if err := verify(ctx, request, signature, signers, principal); err != nil {
		return err
	}
	matched, err := ConsumedFor(spentDir, request, entry)
	if err != nil {
		return err
	}
	if !matched {
		return errors.New("priority ticket was not accepted or has already started")
	}
	return nil
}

type spentRecord struct {
	Request  Request `json:"request"`
	Entry    string  `json:"entry"`
	Accepted int64   `json:"accepted"`
}

// ConsumedFor says whether the exact request holds the consumed nonce. A
// queue observer must also independently Verify the signed request and bind
// it to the ticket it read; the marker itself is not authentication.
func ConsumedFor(dir string, request Request, entry string) (bool, error) {
	if !hexDigest(request.Nonce) || !validTicket(entry) {
		return false, errors.New("invalid priority nonce")
	}
	_, err := os.Lstat(filepath.Join(dir, request.Nonce+".started"))
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	file, err := os.OpenFile(filepath.Join(dir, request.Nonce),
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
		return false, errors.New("priority nonce marker is not a regular file")
	}
	got, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil {
		return false, err
	}
	var record spentRecord
	if err := json.Unmarshal(got, &record); err != nil {
		return false, err
	}
	if record.Request != request || record.Entry != entry {
		return false, nil
	}
	accepted := time.Unix(record.Accepted, 0)
	return request.valid(accepted) == nil, nil
}

// verify runs ssh-keygen to check that signature signs the request's bytes
// for principal in the signers file, in this package's namespace. The
// signature goes in a temporary file that is removed after. It rejects an
// empty signature or one over 16 KiB.
//
// It does not compare the request with a ticket; Verify does.
func verify(ctx context.Context, request Request, signature []byte,
	signers, principal string) error {
	if len(signature) == 0 || len(signature) > 16*1024 {
		return errors.New("invalid priority signature size")
	}
	file, err := os.CreateTemp("", "game-priority-signature-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(signature)
	err = errors.Join(err, file.Close())
	if err != nil {
		return err
	}
	message, err := request.Bytes()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "ssh-keygen", "-Y", "verify", "-n",
		Namespace, "-f", signers, "-I", principal, "-s", file.Name())
	cmd.Stdin = strings.NewReader(string(message))
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("priority signature did not verify: %s: %w",
			strings.TrimSpace(string(output)), err)
	}
	return nil
}

// consume creates a marker exclusively, so only one process can accept a
// nonce even when independent queue contenders verify it at the same time.
func consume(dir string, request Request, entry string, now time.Time) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, request.Nonce),
		os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("priority approval was already consumed")
	}
	if err != nil {
		return err
	}
	body, err := json.Marshal(spentRecord{Request: request, Entry: entry,
		Accepted: now.Unix()})
	if err == nil {
		_, err = file.Write(body)
	}
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

// MarkStarted consumes a queued priority grant when its ticket gets a lane.
// The caller independently verifies and binds it while holding the admission
// lock. A started marker remains so the same approval cannot be used again.
func MarkStarted(dir string, request Request, entry string) error {
	matched, err := ConsumedFor(dir, request, entry)
	if err != nil {
		return err
	}
	if !matched {
		return errors.New("priority grant was not queued or has already started")
	}
	file, err := os.OpenFile(filepath.Join(dir, request.Nonce+".started"),
		os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("priority grant has already started")
	}
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}

// Sign asks an SSH agent or private-key provider to approve this request.
// key is a public-key path for an agent, or a private-key path accepted by
// ssh-keygen. errs remains attached to the operator's terminal for prompts.
func Sign(ctx context.Context, request Request, key string,
	errs io.Writer) ([]byte, error) {
	if err := request.valid(time.Now()); err != nil {
		return nil, err
	}
	if key == "" {
		return nil, errors.New("priority signing key is not configured")
	}
	message, err := request.Bytes()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "ssh-keygen", "-Y", "sign", "-n",
		Namespace, "-f", key)
	cmd.Stdin, cmd.Stderr = strings.NewReader(string(message)), errs
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("priority approval: %w", err)
	}
	return output, nil
}
