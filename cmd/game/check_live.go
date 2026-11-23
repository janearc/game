package main

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// checkOutput serializes the progress timer and a subprocess's output.
type checkOutput struct {
	mu  sync.Mutex
	out io.Writer
}

// Write keeps concurrent progress and subprocess output in order.
func (out *checkOutput) Write(p []byte) (int, error) {
	out.mu.Lock()
	defer out.mu.Unlock()
	return out.out.Write(p)
}

// checkProgress names a stage and says when it is still running.
func checkProgress(out io.Writer, live bool, stage string) func() {
	return checkProgressEvery(out, live, stage, 15*time.Second)
}

// checkProgressEvery allows the progress interval to be tested quickly.
func checkProgressEvery(out io.Writer, live bool, stage string,
	interval time.Duration) func() {
	if !live {
		return func() {}
	}
	fmt.Fprintf(out, "check: %s\n", stage)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		began := time.Now()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				fmt.Fprintf(out, "check: still %s (%s)\n", stage,
					time.Since(began).Round(time.Second))
			}
		}
	}()
	return func() { close(stop); <-stopped }
}

// checkLines applies the normal test-output filter as complete lines arrive.
type checkLines struct {
	out io.Writer
	buf bytes.Buffer
}

// Write displays complete test-output lines and holds any partial line.
func (lines *checkLines) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		end := bytes.IndexByte(p, '\n')
		if end < 0 {
			_, _ = lines.buf.Write(p)
			break
		}
		_, _ = lines.buf.Write(p[:end])
		if err := lines.say(lines.buf.String()); err != nil {
			return 0, err
		}
		lines.buf.Reset()
		p = p[end+1:]
	}
	return n, nil
}

// finish displays any final line that ended without a newline.
func (lines *checkLines) finish() error {
	return lines.say(lines.buf.String())
}

// say omits empty package lines and coverage, as the buffered path does.
func (lines *checkLines) say(line string) error {
	line = strings.TrimSuffix(line, "\n")
	line, _, _ = strings.Cut(line, "\tcoverage: ")
	if line != "" && !strings.Contains(line, "no test files") {
		_, err := fmt.Fprintln(lines.out, line)
		return err
	}
	return nil
}

// checkTestsLive keeps the output for evidence while showing it as it arrives.
func checkTestsLive(dir, name string, out io.Writer, group string,
	args ...string) (string, error) {
	done := checkProgress(out, true, "testing "+group)
	defer done()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var saved bytes.Buffer
	lines := &checkLines{out: out}
	cmd.Stdout = io.MultiWriter(&saved, lines)
	cmd.Stderr = out
	err := cmd.Run()
	if finish := lines.finish(); err == nil {
		err = finish
	}
	if err != nil {
		return saved.String(), fmt.Errorf("%s: %w", name, err)
	}
	return saved.String(), nil
}
