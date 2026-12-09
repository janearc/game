package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/janearc/game/internal/priority"
)

// priorityApprover holds private temporary copies of a machine-trusted public
// key for an operator's one request. It never holds a private signing key.
type priorityApprover struct {
	key       string
	signers   string
	principal string
	cleanup   func()
}

// newPriorityApprover reads the priority policy at path and writes the
// temporary key and signers files an approval needs. Its cleanup removes them.
func newPriorityApprover(path string) (*priorityApprover, error) {
	policy, err := priority.ReadPolicy(path)
	if err != nil {
		return nil, err
	}
	key, signers, cleanup, err := policy.Files("")
	if err != nil {
		return nil, err
	}
	return &priorityApprover{key: key, signers: signers,
		principal: policy.Principal(), cleanup: cleanup}, nil
}

type prioritySigner func(context.Context, priority.Request, string,
	io.Writer) ([]byte, error)

// approve shows the exact lane, directory and command before invoking the
// SSH agent. It refuses a request whose signed fields would describe a
// different command from the one shown to the operator.
func (approver *priorityApprover) approve(ctx context.Context,
	request priority.Request, lane, dir string, command []string,
	out io.Writer, sign prioritySigner) ([]byte, error) {
	digest, summary, err := priority.Describe(lane, dir, command)
	if err != nil {
		return nil, err
	}
	if request.Lane != lane || request.Digest != digest {
		return nil, errors.New("priority approval does not match the command")
	}
	if _, err := fmt.Fprintln(out, summary); err != nil {
		return nil, fmt.Errorf("show priority request: %w", err)
	}
	return sign(ctx, request, approver.key, out)
}

// priorityApproverForMachine leaves policy under HOME, where all processes
// sharing Game's machine queues can use the same authority.
func priorityApproverForMachine() (*priorityApprover, error) {
	path, err := priority.PolicyPath()
	if err != nil {
		return nil, err
	}
	approver, err := newPriorityApprover(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("set up the machine priority signer in %s: %w",
			path, err)
	}
	return approver, err
}
