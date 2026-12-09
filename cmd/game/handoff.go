package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
	"golang.org/x/sys/unix"
)

// gpuHandoffVerb starts a trusted guardian holding a newly acquired Game lane.
func gpuHandoffVerb(_ repo.Repo, cfg config.Config, call pzm.Call) error {
	command := call.Args()
	if len(command) == 0 {
		return fmt.Errorf("gpu-handoff needs a trusted guardian command")
	}
	for _, mark := range filepath.SplitList(startedUnder) {
		kind, _, found := strings.Cut(mark, "=")
		if found && kind == gpuLane {
			return fmt.Errorf("gpu-handoff cannot borrow an inherited GPU lane")
		}
	}
	var extra *os.File
	if call.Given("forward-fd") {
		var err error
		extra, err = duplicateForwardFD(call.Value("forward-fd"))
		if err != nil {
			return err
		}
		defer extra.Close()
	}
	here := cwd()
	run := lanes.Commanding(here, strings.Join(command, " "))
	held, err := takeLaneIn(context.Background(), lanesOf(cfg), gpuLane,
		run, os.Stderr)
	if err != nil {
		return err
	}
	if held.seat == nil {
		return fmt.Errorf("gpu-handoff needs its own GPU lane")
	}
	err = handoffGuardianWithExtra(held.seat, here, command,
		30*time.Second, extra)
	unmark(gpuLane)
	return err
}

// handoffGuardian never unlinks a ticket after the recipient has started.
// A missing acknowledgement cannot establish whether that recipient lives.
func handoffGuardian(seat *lanes.Seat, dir string, command []string,
	timeout time.Duration) (err error) {
	return handoffGuardianWithExtra(seat, dir, command, timeout, nil)
}

// duplicateForwardFD preserves the caller's open description, not its path.
func duplicateForwardFD(text string) (*os.File, error) {
	fd, err := strconv.Atoi(text)
	if err != nil || fd < 3 {
		return nil, fmt.Errorf("forward-fd must name an open descriptor at least 3")
	}
	syscall.ForkLock.Lock()
	defer syscall.ForkLock.Unlock()
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
	if err != nil {
		return nil, fmt.Errorf("inspect forward-fd: %w", err)
	}
	_, err = unix.FcntlInt(uintptr(fd), unix.F_SETFD, flags|unix.FD_CLOEXEC)
	if err != nil {
		return nil, fmt.Errorf("protect forward-fd: %w", err)
	}
	copyFD, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("duplicate forward-fd: %w", err)
	}
	file := os.NewFile(uintptr(copyFD), "forwarded capability")
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		if err != nil {
			return nil, fmt.Errorf("inspect forward-fd: %w", err)
		}
		return nil, fmt.Errorf("forward-fd must be a regular file")
	}
	return file, nil
}

// handoffGuardianWithExtra starts command in its own session as the guardian,
// passing it the seat's ticket and lane files and a readiness pipe, and extra
// as a fourth file when it is not nil. It waits up to timeout for the
// readiness byte.
//
// Before the start a failure leaves the seat; after it, the seat gives up
// Game's copies of the files.
func handoffGuardianWithExtra(seat *lanes.Seat, dir string, command []string,
	timeout time.Duration, extra *os.File) (err error) {
	started := false
	defer func() {
		if started {
			if closeErr := seat.Relinquish(); closeErr != nil {
				err = errors.Join(err, fmt.Errorf("guardian handoff "+
					"uncertain: relinquishing Game copies: %w", closeErr))
			}
		} else {
			err = errors.Join(err, seat.Leave(false))
		}
	}()
	ticket, lane, err := seat.HandoffFiles()
	if err != nil {
		return err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	defer writer.Close()
	if err = reader.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer null.Close()
	cmd := exec.Command(command[0], command[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = null, null, null
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, laneMark+"=") {
			cmd.Env = append(cmd.Env, value)
		}
	}
	cmd.ExtraFiles = []*os.File{ticket, lane, writer}
	version := "1"
	if extra != nil {
		version = "2"
		cmd.ExtraFiles = append(cmd.ExtraFiles, extra)
	}
	cmd.Env = append(cmd.Env, "GAME_GPU_HANDOFF="+version)
	if err = cmd.Start(); err != nil {
		return fmt.Errorf("starting guardian: %w", err)
	}
	started = true
	go func() { _ = cmd.Wait() }()
	_ = writer.Close()
	var ack [1]byte
	if _, err = io.ReadFull(reader, ack[:]); err != nil {
		return fmt.Errorf("guardian handoff uncertain: %w", err)
	}
	if ack[0] != 'R' {
		return fmt.Errorf("guardian handoff uncertain: invalid readiness byte")
	}
	return nil
}
