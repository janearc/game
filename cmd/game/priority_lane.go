package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/priority"
)

// queueWithPriority makes all new waiters use the same machine policy when
// one is configured. With no policy, ordinary work uses the existing queue.
func queueWithPriority(known laneSet, kind, dir string,
	required bool) (lanes.Queue, func(), error) {
	queue := known.queueFor(kind, dir)
	path, err := priority.PolicyPath()
	if err != nil {
		return optionalPriority(queue, required, err)
	}
	policy, err := priority.ReadPolicy(path)
	if err != nil {
		return optionalPriority(queue, required, err)
	}
	_, signers, cleanup, err := policy.Files("")
	if err != nil {
		return optionalPriority(queue, required, err)
	}
	queue = queue.Prioritizing(&lanes.PriorityPolicy{Signers: signers,
		Principal:  policy.Principal(),
		SpentDir:   filepath.Join(dir, "priority-spent"),
		PolicyPath: path, PolicyFingerprint: policy.Fingerprint()})
	return queue, cleanup, nil
}

// optionalPriority keeps ordinary unsigned work running if the optional
// priority policy is absent or unusable. Priority requests fail clearly.
func optionalPriority(queue lanes.Queue, required bool,
	err error) (lanes.Queue, func(), error) {
	if required {
		return queue, nil, fmt.Errorf("priority policy: %w", err)
	}
	return queue, func() {}, nil
}

// inPriorityLane asks for a per-request signature before joining the queue.
// The running command cannot reuse its approval for another admission.
func inPriorityLane(dir string, known laneSet, kind string,
	command []string) error {
	// Keep the signed argument boundaries fixed until the child is started.
	command = slices.Clone(command)
	ctx := context.Background()
	queueDir, err := laneFolder(kind)
	if err != nil {
		return err
	}
	queue, cleanQueue, err := queueWithPriority(known, kind, queueDir, true)
	if err != nil {
		return err
	}
	defer cleanQueue()
	if inherited(queue, kind) {
		return errors.New("priority is unnecessary inside a held lane")
	}
	if later := known.heldAfter(kind); later != "" {
		return fmt.Errorf(outOfOrder, later, kind, kind, later)
	}
	approver, err := priorityApproverForMachine()
	if err != nil {
		return err
	}
	defer approver.cleanup()
	run := lanes.PriorityCommanding(dir, command)
	reservation, err := queue.PreparePriority(run)
	if err != nil {
		return err
	}
	signature, err := approver.approve(ctx, reservation.Request(), kind, dir,
		command, os.Stderr, priority.Sign)
	if err != nil {
		return err
	}
	seat, err := reservation.Join(ctx, signature)
	if err != nil {
		return err
	}
	held := &lane{kind: kind, seat: seat, errs: os.Stderr}
	if err := seat.Wait(ctx, held.told); err != nil {
		return errors.Join(err, seat.Leave(false))
	}
	mark(kind, seat.Lane())
	// The queue has finished verifying the request. Remove temporary public
	// files before the child runs, since its exit code may end Game directly.
	approver.cleanup()
	cleanQueue()
	return runInHeld(dir, []*lane{held}, command)
}
