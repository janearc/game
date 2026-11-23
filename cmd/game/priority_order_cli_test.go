package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// waitPriorityPath waits for a child to reach a named point in the run.
func waitPriorityPath(t *testing.T, path string) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", filepath.Base(path))
}

func waitPriorityTickets(t *testing.T, queue string, want int) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		files, err := filepath.Glob(filepath.Join(queue, "*.ticket"))
		if err == nil && len(files) >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("queue did not reach %d tickets", want)
}

func priorityChild(ctx context.Context, dir, home string, args ...string) (*exec.Cmd, *bytes.Buffer) {
	child := exec.CommandContext(ctx, os.Args[0], args...)
	child.Env = append(os.Environ(), "HOME="+home, "GAME_HOME="+home,
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"), asMain+"=1",
		"GAME_LANES=", "PRIORITY_TEST_DIR="+dir)
	var out bytes.Buffer
	child.Stdout, child.Stderr = &out, &out
	return child, &out
}

// The real CLI must not preempt a running process. Once that process lets
// go, a separately approved request passes an ordinary waiter, which then
// starts when the priority command leaves its lane.
func TestPriorityLaneJumpsWaitingButNotRunningWork(t *testing.T) {
	for _, tool := range []string{"ssh-agent", "ssh-add", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	gen := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("make disposable key: %v: %s", err, out)
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	policy := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(policy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(policy, "priority-signers"),
		append([]byte("ada "), public...), 0o600); err != nil {
		t.Fatal(err)
	}
	sockets, err := os.MkdirTemp("/tmp", "game-priority-order-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockets)
	probe := exec.Command("ssh-agent", "-a", filepath.Join(sockets, "probe.sock"), "/usr/bin/true")
	if out, err := probe.CombinedOutput(); err != nil {
		if strings.Contains(string(out), "Operation not permitted") ||
			strings.Contains(string(out), "Address family not supported") {
			t.Skipf("this sandbox does not allow a disposable SSH agent: %s", out)
		}
		t.Fatalf("start disposable agent: %v: %s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var children []*exec.Cmd
	defer func() {
		cancel()
		for _, child := range children {
			_ = child.Wait()
		}
	}()
	cache := filepath.Join(home, "cache")
	if runtime.GOOS == "darwin" {
		cache = filepath.Join(home, "Library", "Caches")
	}
	queue := filepath.Join(cache, "game", "lanes", "gpu")
	command := func(name string) []string {
		script := fmt.Sprintf(`touch "$PRIORITY_TEST_DIR/%s"; `+
			`while [ ! -e "$PRIORITY_TEST_DIR/%s-release" ]; do sleep .05; done`, name, name)
		return []string{"lane", "gpu", "--", "/bin/sh", "-c", script}
	}
	running, runningOut := priorityChild(ctx, dir, home, command("running")...)
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	children = append(children, running)
	waitPriorityPath(t, filepath.Join(dir, "running"))
	normal, normalOut := priorityChild(ctx, dir, home, command("normal")...)
	if err := normal.Start(); err != nil {
		t.Fatal(err)
	}
	children = append(children, normal)
	waitPriorityTickets(t, queue, 2)
	priorityScript := `touch "$PRIORITY_TEST_DIR/priority"; ` +
		`while [ ! -e "$PRIORITY_TEST_DIR/priority-release" ]; do sleep .05; done`
	agentScript := `ssh-add "$PRIORITY_TEST_KEY" >/dev/null || exit 21; ` +
		`exec "$PRIORITY_TEST_GAME" lane --priority gpu -- /bin/sh -c "$PRIORITY_TEST_SCRIPT"`
	agent := exec.CommandContext(ctx, "ssh-agent", "-a", filepath.Join(sockets, "agent.sock"),
		"/bin/sh", "-c", agentScript)
	agent.Env = append(os.Environ(), "HOME="+home, "GAME_HOME="+home,
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"), asMain+"=1", "GAME_LANES=",
		"PRIORITY_TEST_DIR="+dir, "PRIORITY_TEST_KEY="+key,
		"PRIORITY_TEST_GAME="+os.Args[0], "PRIORITY_TEST_SCRIPT="+priorityScript)
	var agentOut bytes.Buffer
	agent.Stdout, agent.Stderr = &agentOut, &agentOut
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	children = append(children, agent)
	waitPriorityTickets(t, queue, 3)
	if _, err := os.Stat(filepath.Join(dir, "priority")); !os.IsNotExist(err) {
		t.Fatal("priority work preempted a running command")
	}
	if err := os.WriteFile(filepath.Join(dir, "running-release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitPriorityPath(t, filepath.Join(dir, "priority"))
	if _, err := os.Stat(filepath.Join(dir, "normal")); !os.IsNotExist(err) {
		t.Fatal("ordinary work started before the approved request")
	}
	if err := os.WriteFile(filepath.Join(dir, "priority-release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitPriorityPath(t, filepath.Join(dir, "normal"))
	if err := os.WriteFile(filepath.Join(dir, "normal-release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, child := range map[string]*exec.Cmd{"running": running, "priority": agent, "normal": normal} {
		if err := child.Wait(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !strings.Contains(agentOut.String(), "priority request for gpu lane") {
		t.Errorf("priority approval was not displayed: %s", agentOut.String())
	}
	if t.Failed() {
		t.Logf("running: %s\nnormal: %s\npriority: %s", runningOut, normalOut, &agentOut)
	}
}
