package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/janearc/game/internal/lanes"
)

func TestHandoffGuardian(t *testing.T) {
	version := os.Getenv("GAME_GPU_HANDOFF")
	if version != "1" && version != "2" {
		return
	}
	dir := os.Getenv("GAME_HANDOFF_TEST_DIR")
	defer os.WriteFile(filepath.Join(dir, "guardian-exited"), nil, 0600)
	if os.Getenv(laneMark) != "" {
		t.Fatal("guardian inherited a pathname mark")
	}
	ticket := os.NewFile(3, "ticket")
	lane := os.NewFile(4, "lane")
	ready := os.NewFile(5, "ready")
	var extra *os.File
	if version == "2" {
		extra = os.NewFile(6, "forwarded lock")
		defer extra.Close()
	}
	defer ticket.Close()
	defer lane.Close()
	defer ready.Close()
	if err := os.WriteFile(filepath.Join(dir, "guardian-group"), []byte(strconv.Itoa(syscall.Getpgrp())), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "guardian-started"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("GAME_HANDOFF_TEST_REPLY") == "drop" {
		if extra == nil {
			t.Fatal("missing forwarded lock")
		}
		if _, err := ready.Write([]byte("R")); err != nil {
			t.Fatal(err)
		}
		_ = ready.Close()
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(dir, "drop-forward")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := extra.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "forward-dropped"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		return
	}
	if os.Getenv("GAME_HANDOFF_TEST_REPLY") == "child" {
		child := exec.Command(os.Args[0], "-test.run=^TestHandoffChild$")
		child.Env = append(os.Environ(), "GAME_HANDOFF_CHILD=1")
		child.ExtraFiles = []*os.File{ticket, lane}
		if extra != nil {
			child.ExtraFiles = append(child.ExtraFiles, extra)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		if err := child.Process.Release(); err != nil {
			t.Fatal(err)
		}
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(dir, "child-ready")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if _, err := os.Stat(filepath.Join(dir, "child-ready")); err != nil {
			t.Fatal(err)
		}
		if _, err := ready.Write([]byte("R")); err != nil {
			t.Fatal(err)
		}
		_ = ready.Close()
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(dir, "kill-guardian")); err == nil {
				_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		return
	}
	if os.Getenv("GAME_HANDOFF_TEST_REPLY") == "wait" {
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(dir, "allow")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if os.Getenv("GAME_HANDOFF_TEST_REPLY") != "none" && os.Getenv("GAME_HANDOFF_TEST_REPLY") != "hold" {
		reply := os.Getenv("GAME_HANDOFF_TEST_REPLY")
		if reply == "wait" {
			reply = "R"
		}
		if _, err := ready.Write([]byte(reply)); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("GAME_HANDOFF_TEST_REPLY") != "hold" {
		_ = ready.Close()
	}
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHandoffChild(t *testing.T) {
	if os.Getenv("GAME_HANDOFF_CHILD") != "1" {
		return
	}
	dir := os.Getenv("GAME_HANDOFF_TEST_DIR")
	defer os.WriteFile(filepath.Join(dir, "child-exited"), nil, 0600)
	ticket, lane := os.NewFile(3, "ticket"), os.NewFile(4, "lane")
	defer ticket.Close()
	defer lane.Close()
	if os.Getenv("GAME_GPU_HANDOFF") == "2" {
		extra := os.NewFile(5, "forwarded lock")
		defer extra.Close()
	}
	parent := os.Getppid()
	if err := os.WriteFile(filepath.Join(dir, "child-ready"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		if os.Getppid() != parent {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if os.Getppid() == parent {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "guardian-dead"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(until) {
		if _, err := os.Stat(filepath.Join(dir, "release-child")); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestGameDeathDuringGuardianHandoff(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	var out, errs bytes.Buffer
	cmd := gameIn(t, dir, home, &out, &errs, "gpu-handoff", "--", "/usr/bin/env", asMain+"=0", os.Args[0], "-test.run=^TestHandoffGuardian$")
	cmd.Env = append(cmd.Env, "GAME_HANDOFF_TEST_DIR="+dir, "GAME_HANDOFF_TEST_REPLY=wait")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := false
	defer func() {
		_ = os.WriteFile(filepath.Join(dir, "release"), nil, 0600)
		_ = os.WriteFile(filepath.Join(dir, "allow"), nil, 0600)
		if !done {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(dir, "guardian-exited")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	deadline := time.Now().Add(inLanePatience)
	for {
		if _, err := os.Stat(filepath.Join(dir, "guardian-started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("guardian never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	guardianGroup, err := os.ReadFile(filepath.Join(dir, "guardian-group"))
	if err != nil {
		t.Fatal(err)
	}
	gameGroup, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if string(guardianGroup) == strconv.Itoa(gameGroup) {
		t.Fatal("guardian still shares Game's process group")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_, _ = cmd.Process.Wait()
	done = true
	lanePath := filepath.Join(home, "Library", "Caches", "game", "lanes", "gpu", "lane-1")
	lane, err := os.Open(lanePath)
	if err != nil {
		t.Fatal(err)
	}
	defer lane.Close()
	if err = syscall.Flock(int(lane.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != syscall.EWOULDBLOCK {
		t.Fatalf("guardian did not retain lane: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dir, "allow"), nil, 0600)
}

func TestGPUHandoffWaitsForPriorGameTicket(t *testing.T) {
	home, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	start := func(dir string) *exec.Cmd {
		var out, errs bytes.Buffer
		cmd := gameIn(t, dir, home, &out, &errs, "gpu-handoff", "--", "/usr/bin/env", asMain+"=0", os.Args[0], "-test.run=^TestHandoffGuardian$")
		cmd.Env = append(cmd.Env, "GAME_HANDOFF_TEST_DIR="+dir, "GAME_HANDOFF_TEST_REPLY=R")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	await := func(path string) {
		until := time.Now().Add(inLanePatience)
		for time.Now().Before(until) {
			if _, err := os.Stat(path); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", path)
	}
	defer func() {
		for _, dir := range []string{first, second} {
			_ = os.WriteFile(filepath.Join(dir, "release"), nil, 0600)
		}
		for _, dir := range []string{first, second} {
			if _, err := os.Stat(filepath.Join(dir, "guardian-started")); err == nil {
				until := time.Now().Add(5 * time.Second)
				for time.Now().Before(until) {
					if _, err := os.Stat(filepath.Join(dir, "guardian-exited")); err == nil {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
		}
	}()
	one := start(first)
	if err := one.Wait(); err != nil {
		t.Fatal(err)
	}
	two := start(second)
	finished := false
	defer func() {
		if !finished {
			_ = two.Process.Kill()
			_, _ = two.Process.Wait()
		}
	}()
	until := time.Now().Add(inLanePatience)
	for time.Now().Before(until) {
		tickets, _ := filepath.Glob(filepath.Join(lanesUnder(t, home), "gpu", "*.ticket"))
		if len(tickets) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tickets, _ := filepath.Glob(filepath.Join(lanesUnder(t, home), "gpu", "*.ticket"))
	if len(tickets) < 2 {
		t.Fatal("second Game did not join the queue")
	}
	if _, err := os.Stat(filepath.Join(second, "guardian-started")); !os.IsNotExist(err) {
		t.Fatalf("second guardian started before lane was released: %v", err)
	}
	if err := os.WriteFile(filepath.Join(first, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	await(filepath.Join(first, "guardian-exited"))
	await(filepath.Join(second, "guardian-started"))
	if err := two.Wait(); err != nil {
		t.Fatal(err)
	}
	finished = true
	if err := os.WriteFile(filepath.Join(second, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	await(filepath.Join(second, "guardian-exited"))
}

func TestHandoffReadinessAndUncertainFailures(t *testing.T) {
	for _, tt := range []struct {
		name, reply string
		wantErr     bool
	}{{"ready", "R", false}, {"bad", "X", true}, {"eof", "none", true}, {"timeout", "hold", true}} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GAME_HANDOFF_TEST_DIR", dir)
			t.Setenv("GAME_HANDOFF_TEST_REPLY", tt.reply)
			t.Setenv(laneMark, "gpu=/stale/mark")
			t.Cleanup(func() {
				_ = os.WriteFile(filepath.Join(dir, "release"), nil, 0600)
				if _, err := os.Stat(filepath.Join(dir, "guardian-started")); err == nil {
					until := time.Now().Add(5 * time.Second)
					for time.Now().Before(until) {
						if _, err := os.Stat(filepath.Join(dir, "guardian-exited")); err == nil {
							break
						}
						time.Sleep(10 * time.Millisecond)
					}
				}
			})
			q := lanes.At(dir, lanes.Machine()).AtMost(1)
			seat, err := q.Join(lanes.Of(dir))
			if err != nil {
				t.Fatal(err)
			}
			if err = seat.Wait(context.Background(), func(lanes.Standing) {}); err != nil {
				t.Fatal(err)
			}
			err = handoffGuardian(seat, dir, []string{os.Args[0], "-test.run=^TestHandoffGuardian$"}, 250*time.Millisecond)
			if (err != nil) != tt.wantErr || (err != nil && !strings.Contains(err.Error(), "uncertain")) {
				t.Fatalf("handoff: %v", err)
			}
			lane, err := os.Open(filepath.Join(dir, "lane-1"))
			if err != nil {
				t.Fatal(err)
			}
			defer lane.Close()
			if err = syscall.Flock(int(lane.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != syscall.EWOULDBLOCK {
				t.Fatalf("guardian lost lane: %v", err)
			}
			if err = os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			until := time.Now().Add(5 * time.Second)
			for time.Now().Before(until) {
				if syscall.Flock(int(lane.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("guardian did not release lane")
		})
	}
}

func TestHandoffFailureBeforeStartReleasesTicket(t *testing.T) {
	dir := t.TempDir()
	q := lanes.At(dir, lanes.Machine()).AtMost(1)
	seat, err := q.Join(lanes.Of(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err = seat.Wait(context.Background(), func(lanes.Standing) {}); err != nil {
		t.Fatal(err)
	}
	err = handoffGuardian(seat, dir, []string{filepath.Join(dir, "missing-guardian")}, time.Second)
	if err == nil || strings.Contains(err.Error(), "uncertain") {
		t.Fatalf("incorrect startup failure: %v", err)
	}
	status, err := q.Look()
	if err != nil {
		t.Fatal(err)
	}
	_ = status
	files, err := filepath.Glob(filepath.Join(dir, "*.ticket"))
	if err != nil || len(files) != 0 {
		t.Fatalf("ticket remains: %v %v", files, err)
	}
}

func TestGPUHandoffRefusesInheritedMark(t *testing.T) {
	for _, mark := range []string{"gpu=/stale/mark", "gpu=", "gpu=:gpu=/another/mark"} {
		home, dir := t.TempDir(), t.TempDir()
		var out, errs bytes.Buffer
		cmd := gameIn(t, dir, home, &out, &errs, "gpu-handoff", "--", "touch", filepath.Join(dir, "ran"))
		cmd.Env = append(cmd.Env, laneMark+"="+mark)
		if code := endedWith(t, cmd.Run()); code == 0 || !strings.Contains(errs.String(), "cannot borrow") {
			t.Fatalf("did not refuse %q: %d %s", mark, code, errs.String())
		}
		if _, err := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(err) {
			t.Fatalf("guardian ran: %v", err)
		}
	}
}

func TestGuardianDeathLeavesCooperativeChildHoldingBothLocks(t *testing.T) {
	home, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	workerPath := filepath.Join(first, "worker.lock")
	worker, err := os.OpenFile(workerPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	if err = syscall.Flock(int(worker.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	start := func(dir, reply string) *exec.Cmd {
		var out, errs bytes.Buffer
		args := []string{"gpu-handoff"}
		if reply == "child" {
			args = append(args, "--forward-fd", "3")
		}
		args = append(args, "--", "/usr/bin/env", asMain+"=0", os.Args[0], "-test.run=^TestHandoffGuardian$")
		cmd := gameIn(t, dir, home, &out, &errs, args...)
		if reply == "child" {
			cmd.ExtraFiles = []*os.File{worker}
		}
		cmd.Env = append(cmd.Env, "GAME_HANDOFF_TEST_DIR="+dir, "GAME_HANDOFF_TEST_REPLY="+reply)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	await := func(path string) {
		until := time.Now().Add(inLanePatience)
		for time.Now().Before(until) {
			if _, err := os.Stat(path); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", path)
	}
	defer func() {
		_ = os.WriteFile(filepath.Join(first, "kill-guardian"), nil, 0600)
		_ = os.WriteFile(filepath.Join(first, "release-child"), nil, 0600)
		_ = os.WriteFile(filepath.Join(second, "release"), nil, 0600)
		for _, item := range []struct{ dir, start, end string }{{first, "child-ready", "child-exited"}, {second, "guardian-started", "guardian-exited"}} {
			if _, err := os.Stat(filepath.Join(item.dir, item.start)); err == nil {
				until := time.Now().Add(5 * time.Second)
				for time.Now().Before(until) {
					if _, err := os.Stat(filepath.Join(item.dir, item.end)); err == nil {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
		}
	}()
	one := start(first, "child")
	if err := one.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := worker.Close(); err != nil {
		t.Fatal(err)
	}
	two := start(second, "R")
	done := false
	defer func() {
		if !done {
			_ = two.Process.Kill()
			_, _ = two.Process.Wait()
		}
	}()
	queue := filepath.Join(lanesUnder(t, home), "gpu")
	until := time.Now().Add(inLanePatience)
	var tickets []string
	for time.Now().Before(until) {
		tickets, _ = filepath.Glob(filepath.Join(queue, "*.ticket"))
		if len(tickets) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(tickets) < 2 {
		t.Fatal("second Game did not join")
	}
	if err := os.WriteFile(filepath.Join(first, "kill-guardian"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	await(filepath.Join(first, "guardian-dead"))
	for _, path := range []string{tickets[0], filepath.Join(queue, "lane-1"), workerPath} {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		_ = file.Close()
		if err != syscall.EWOULDBLOCK {
			t.Fatalf("child did not retain %s: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(second, "guardian-started")); !os.IsNotExist(err) {
		t.Fatalf("second started during live child: %v", err)
	}
	if err := os.WriteFile(filepath.Join(first, "release-child"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	await(filepath.Join(first, "child-exited"))
	await(filepath.Join(second, "guardian-started"))
	if err := two.Wait(); err != nil {
		t.Fatal(err)
	}
	done = true
	if err := os.WriteFile(filepath.Join(second, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	await(filepath.Join(second, "guardian-exited"))
}
