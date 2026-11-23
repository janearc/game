package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestForwardRejectsInvalidDescriptors(t *testing.T) {
	for _, text := range []string{"", "-1", "0", "1", "2", "99999999", "not-a-number"} {
		if f, err := duplicateForwardFD(text); err == nil {
			_ = f.Close()
			t.Fatalf("accepted %q", text)
		}
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if f, err := duplicateForwardFD(strconv.Itoa(int(r.Fd()))); err == nil {
		_ = f.Close()
		t.Fatal("accepted a pipe")
	}
}

func TestForwardHighSourceDoesNotLeakAnotherCopy(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	path := filepath.Join(dir, "worker.lock")
	worker, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	if err = syscall.Flock(int(worker.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	var out, errs bytes.Buffer
	cmd := gameIn(t, dir, home, &out, &errs, "gpu-handoff", "--forward-fd", "13", "--", "/usr/bin/env", asMain+"=0", os.Args[0], "-test.run=^TestHandoffGuardian$")
	cmd.Env = append(cmd.Env, "GAME_HANDOFF_TEST_DIR="+dir, "GAME_HANDOFF_TEST_REPLY=drop")
	for i := 0; i < 10; i++ {
		cmd.ExtraFiles = append(cmd.ExtraFiles, null)
	}
	cmd.ExtraFiles = append(cmd.ExtraFiles, worker)
	defer func() {
		_ = os.WriteFile(filepath.Join(dir, "drop-forward"), nil, 0600)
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
	}()
	if err := cmd.Run(); err != nil {
		t.Fatalf("handoff: %v %s", err, errs.String())
	}
	if err := worker.Close(); err != nil {
		t.Fatal(err)
	}
	probe, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if err = syscall.Flock(int(probe.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != syscall.EWOULDBLOCK {
		t.Fatalf("forwarded lock absent: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "drop-forward"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		if _, err := os.Stat(filepath.Join(dir, "forward-dropped")); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(dir, "forward-dropped")); err != nil {
		t.Fatal(err)
	}
	if err = syscall.Flock(int(probe.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("a leaked descriptor retained worker lock: %v", err)
	}
}
