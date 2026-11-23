package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The real entry point signs a single queue request using only a disposable
// agent and key. It never asks the machine user's SSH agent to sign.
func TestPriorityLaneWithDisposableSSHAgent(t *testing.T) {
	for _, tool := range []string{"ssh-agent", "ssh-add", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	makeKey := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	if out, err := makeKey.CombinedOutput(); err != nil {
		t.Fatalf("make disposable key: %v: %s", err, out)
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	config := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	policy := append([]byte("ada "), public...)
	if err := os.WriteFile(filepath.Join(config, "priority-signers"), policy, 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(home, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	sockets, err := os.MkdirTemp("/tmp", "game-priority-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockets)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	script := `ssh-add "$PRIORITY_TEST_KEY" >/dev/null || exit 21; ` +
		`"$PRIORITY_TEST_GAME" lane --priority gpu -- ` +
		`"$PRIORITY_TEST_GAME" lane gpu -- /usr/bin/printf executed || exit 22; ` +
		`"$PRIORITY_TEST_GAME" lane --priority gpu -- /usr/bin/false; ` +
		`code=$?; test "$code" -eq 1`
	child := exec.CommandContext(ctx, "ssh-agent", "-a", filepath.Join(sockets, "agent.sock"),
		"/bin/sh", "-c", script)
	child.Env = append(os.Environ(), "HOME="+home, "GAME_HOME="+home, "TMPDIR="+tmp,
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"), asMain+"=1",
		"GAME_LANES=", "PRIORITY_TEST_KEY="+key, "PRIORITY_TEST_GAME="+os.Args[0])
	out, err := child.CombinedOutput()
	if err != nil && (strings.Contains(string(out), "Operation not permitted") ||
		strings.Contains(string(out), "Address family not supported")) {
		t.Skipf("this sandbox does not allow a disposable SSH agent: %s", out)
	}
	if err != nil {
		t.Fatalf("priority lane: %v: %s", err, out)
	}
	text := string(out)
	if !strings.Contains(text, "priority request for gpu lane") ||
		!strings.Contains(text, `"/usr/bin/printf" "executed"`) ||
		!strings.Contains(text, "executed") {
		t.Fatalf("missing approval summary or command output: %s", text)
	}
	shown := strings.Index(text, "priority request for gpu lane")
	signing := strings.Index(text, "Signing data on standard input")
	if signing < 0 || shown > signing {
		t.Fatalf("signing started before the request was shown: %s", text)
	}
	left, err := filepath.Glob(filepath.Join(tmp, "game-priority-*"))
	if err != nil || len(left) != 0 {
		t.Fatalf("temporary key or signature files remain: %v: %v", left, err)
	}
}

func TestPriorityLaneWithoutMachinePolicyDoesNotRun(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range []struct {
		name, policy string
		present      bool
	}{{"missing", "", false}, {"blank", "", true},
		{"malformed", "not a priority signer\n", true}} {
		t.Run(example.name, func(t *testing.T) {
			home := t.TempDir()
			if example.present {
				dir := filepath.Join(home, ".config", "game")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "priority-signers"),
					[]byte(example.policy), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var out, errs strings.Builder
			child := exec.Command(self, "lane", "--priority", "gpu", "--", "/usr/bin/printf", "executed")
			child.Env = append(os.Environ(), "HOME="+home, "GAME_HOME="+home,
				asMain+"=1", "GAME_LANES=")
			child.Stdout, child.Stderr = &out, &errs
			if err := child.Run(); err == nil {
				t.Fatal("a priority request without a valid machine policy passed")
			}
			if strings.Contains(out.String(), "executed") ||
				!strings.Contains(errs.String(), "priority policy") {
				t.Fatalf("command ran or error was unclear: %q %q", out.String(), errs.String())
			}
		})
	}
}

func TestOrdinaryLaneRunsWithoutUsablePriorityPolicy(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range []struct {
		name, policy string
		present      bool
	}{{"missing", "", false}, {"blank", "", true},
		{"malformed", "not a priority signer\n", true}} {
		t.Run(example.name, func(t *testing.T) {
			home := t.TempDir()
			if example.present {
				dir := filepath.Join(home, ".config", "game")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "priority-signers"),
					[]byte(example.policy), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			child := exec.Command(self, "lane", "gpu", "--", "/usr/bin/printf", "executed")
			child.Env = append(os.Environ(), "HOME="+home, "GAME_HOME="+home,
				asMain+"=1", "GAME_LANES=")
			out, err := child.CombinedOutput()
			if err != nil || !strings.Contains(string(out), "executed") {
				t.Fatalf("ordinary work was gated: %v: %s", err, out)
			}
		})
	}
}
