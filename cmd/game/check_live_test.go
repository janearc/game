package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// noticeOutput signals when a completed package has reached the operator.
type noticeOutput struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	heard chan struct{}
	once  sync.Once
}

type progressOutput chan string

func (out progressOutput) Write(p []byte) (int, error) {
	select {
	case out <- string(p):
	default:
	}
	return len(p), nil
}

func TestCheckReportsProgressWhileAStageIsSilent(t *testing.T) {
	out := make(progressOutput, 4)
	stop := checkProgressEvery(&checkOutput{out: out}, true, "vetting",
		10*time.Millisecond)
	defer stop()
	if first := <-out; first != "check: vetting\n" {
		t.Fatalf("first progress %q", first)
	}
	select {
	case next := <-out:
		if !strings.Contains(next, "check: still vetting") {
			t.Fatalf("heartbeat %q", next)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("silent stage gave no heartbeat")
	}
}

func TestCheckStreamsLongLinesInChunks(t *testing.T) {
	var out bytes.Buffer
	lines := &checkLines{out: &out}
	chunk := strings.Repeat("x", 4096)
	for range 256 {
		if _, err := lines.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if out.Len() != 0 {
		t.Fatal("partial line was displayed early")
	}
	if _, err := lines.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	if got, want := out.Len(), len(chunk)*256+1; got != want {
		t.Fatalf("long line has %d bytes, want %d", got, want)
	}
}

func (out *noticeOutput) Write(p []byte) (int, error) {
	out.mu.Lock()
	defer out.mu.Unlock()
	n, err := out.buf.Write(p)
	if strings.Contains(out.buf.String(), "ok\texample/first") {
		out.once.Do(func() { close(out.heard) })
	}
	return n, err
}

func TestCheckStreamsPackageOutputBeforeCommandFinishes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell fixture")
	}
	dir := t.TempDir()
	gate := filepath.Join(dir, "continue")
	script := "printf 'ok\\texample/first\\t1s\\n'; " +
		"while [ ! -e \"$1\" ]; do sleep .05; done; " +
		"printf 'FAIL\\texample/second\\t2s\\n'; exit 1"
	out := &noticeOutput{heard: make(chan struct{})}
	type result struct {
		said string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		said, err := checkTestsLive(dir, "/bin/sh", &checkOutput{out: out},
			"plain", "-c", script, "sh", gate)
		done <- result{said: said, err: err}
	}()
	defer os.WriteFile(gate, nil, 0o600)
	select {
	case <-out.heard:
	case <-time.After(5 * time.Second):
		t.Fatal("package output did not arrive while the command was running")
	}
	select {
	case <-done:
		t.Fatal("command finished before the gate opened")
	default:
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err == nil || !strings.Contains(got.said, "ok\texample/first") ||
		!strings.Contains(got.said, "FAIL\texample/second") {
		t.Fatalf("captured output %q, error %v", got.said, got.err)
	}
}

func TestCheckReportsFailedTestOutputOnce(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.test/failure\n\ngo 1.22\n",
		"failure_test.go": "package failure\nimport \"testing\"\n" +
			"func TestBroken(t *testing.T) { t.Fatal(\"once-sentinel\") }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOWORK", "off")
	var text bytes.Buffer
	out := &checkOutput{out: &text}
	var heard string
	err := testsFor(dir, blankConfig(), run, out, testRun{live: true,
		heard: func(s string) { heard += s }})
	if err == nil {
		t.Fatal("a failing test passed")
	}
	if strings.Contains(err.Error(), "once-sentinel") {
		t.Fatalf("error repeats streamed test output: %v", err)
	}
	if n := strings.Count(text.String(), "once-sentinel"); n != 1 {
		t.Fatalf("failure printed %d times: %s", n, text.String())
	}
	if n := strings.Count(heard, "once-sentinel"); n != 1 {
		t.Fatalf("evidence heard the failure %d times: %s", n, heard)
	}
}

func TestCheckReportsFailedTestStderrOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell fixture")
	}
	var text bytes.Buffer
	out := &checkOutput{out: &text}
	said, err := checkTestsLive(t.TempDir(), "/bin/sh", out, "plain",
		"-c", "printf 'stderr-once\\n' >&2; exit 3")
	if err == nil || said != "" {
		t.Fatalf("captured stdout %q, error %v", said, err)
	}
	if strings.Contains(err.Error(), "stderr-once") {
		t.Fatalf("error repeats streamed stderr: %v", err)
	}
	if n := strings.Count(text.String(), "stderr-once"); n != 1 {
		t.Fatalf("stderr printed %d times: %s", n, text.String())
	}
}
