package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// runRecord is one durable observation, not an estimate of a whole tree.
type runRecord struct {
	Version       int       `json:"version"`
	Event         string    `json:"event"`
	At            time.Time `json:"at"`
	Run           string    `json:"run,omitempty"`
	Step          int       `json:"step,omitempty"`
	WallSeconds   *float64  `json:"wall_seconds,omitempty"`
	UserSeconds   *float64  `json:"child_user_seconds,omitempty"`
	SystemSeconds *float64  `json:"child_system_seconds,omitempty"`
	ExitCode      *int      `json:"exit_code,omitempty"`
	Outcome       string    `json:"outcome,omitempty"`
}

// runMeasure keeps one invocation in a private, separate JSON lines file.
type runMeasure struct {
	file   *os.File
	failed bool
}

// measureRun creates the record before starting any child.
func measureRun(dir, name string) (*runMeasure, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("run measurement directory: %w", err)
	}
	file, err := os.CreateTemp(dir, "game-run-*.jsonl")
	if err != nil {
		return nil, fmt.Errorf("run measurement file: %w", err)
	}
	measure := &runMeasure{file: file}
	if err := measure.write(
		runRecord{Event: "run_begin", Run: name}); err != nil {
		closing := file.Close()
		removing := os.Remove(file.Name())
		return nil, fmt.Errorf("starting run measurement %s: %w", file.Name(),
			errors.Join(err, closing, removing))
	}
	return measure, nil
}

// write makes a record visible and asks the filesystem to retain it.
func (measure *runMeasure) write(record runRecord) error {
	record.Version = 1
	record.At = time.Now().UTC()
	body, err := json.Marshal(record)
	if err != nil {
		return err
	}
	body = append(body, '\n')
	if _, err = measure.file.Write(body); err != nil {
		return err
	}
	return measure.file.Sync()
}

// note warns once if later evidence cannot be written; work keeps running.
func (measure *runMeasure) note(record runRecord) {
	if measure == nil || measure.failed {
		return
	}
	if err := measure.write(record); err != nil {
		measure.failed = true
		fmt.Fprintf(os.Stderr, "run measurement stopped: %v\n", err)
	}
}

// stepResult records what the operating system reported for the child.
func (measure *runMeasure) stepResult(step int, start time.Time,
	cmd *exec.Cmd, result error) {
	if measure == nil {
		return
	}
	wall := time.Since(start).Seconds()
	record := runRecord{Event: "step_end", Step: step, WallSeconds: &wall}
	if cmd.ProcessState == nil {
		record.Outcome = "start_failed"
	} else {
		user := cmd.ProcessState.UserTime().Seconds()
		system := cmd.ProcessState.SystemTime().Seconds()
		code := cmd.ProcessState.ExitCode()
		record.UserSeconds, record.SystemSeconds = &user, &system
		record.ExitCode = &code
		if result == nil {
			record.Outcome = "succeeded"
		} else {
			record.Outcome = "failed"
		}
	}
	measure.note(record)
}

// close notes whether all steps ended, then closes the evidence file.
func (measure *runMeasure) close(outcome string) {
	if measure == nil {
		return
	}
	measure.note(runRecord{Event: "run_end", Outcome: outcome})
	if err := measure.file.Close(); err != nil && !measure.failed {
		fmt.Fprintf(os.Stderr, "closing run measurement: %v\n", err)
	}
}
