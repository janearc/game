package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// processSampler is the host boundary for a bounded live stack sample.
type processSampler interface {
	Sample(ctx context.Context, pid, seconds int, output string) error
}

type nativeProcessSampler struct{}

// Sample runs the system sample tool on the process, writing to output.
func (nativeProcessSampler) Sample(ctx context.Context, pid, seconds int,
	output string) error {
	cmd := exec.CommandContext(ctx, "/usr/bin/sample", strconv.Itoa(pid),
		strconv.Itoa(seconds), "-file", output)
	if data, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("sample: %w: %s", err, data)
	}
	return nil
}

// observeVerb samples one live process into a private report.
func observeVerb(_ repo.Repo, _ config.Config, call pzm.Call) error {
	if len(call.Args()) != 1 {
		return errors.New("observe wants one process ID")
	}
	pid, err := strconv.Atoi(call.Args()[0])
	if err != nil || pid < 2 {
		return errors.New("observe wants a positive process ID")
	}
	seconds := 3
	if value := call.Value("seconds"); value != "" {
		seconds, err = strconv.Atoi(value)
		if err != nil || seconds < 1 || seconds > 30 {
			return errors.New("--seconds wants 1 through 30")
		}
	}
	out := call.Value("out")
	if !filepath.IsAbs(out) {
		return errors.New("--out wants an absolute file path")
	}
	ctx, cancel := context.WithTimeout(context.Background(),
		time.Duration(seconds+5)*time.Second)
	defer cancel()
	err = observeTo(ctx, nativeProcessSampler{}, pid, seconds, out)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(call.Out(), "process sample: %s\n", out)
	return err
}

// observeTo publishes a private report without overwriting an existing file.
func observeTo(ctx context.Context, sampler processSampler, pid,
	seconds int, out string) error {
	if _, err := os.Lstat(out); err == nil {
		return fmt.Errorf("%s already exists", out)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(out), ".game-sample-")
	if err != nil {
		return err
	}
	path := temp.Name()
	defer os.Remove(path)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := sampler.Sample(ctx, pid, seconds, path); err != nil {
		return err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	return os.Link(path, out)
}
