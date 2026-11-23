package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/lanes"
)

func TestGPUWaitersJSONUsesPrivateQueueWithoutTidying(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	queue := filepath.Join(lanesUnder(t, home), "gpu")
	if err := os.MkdirAll(queue, 0700); err != nil {
		t.Fatal(err)
	}
	dead := filepath.Join(queue, "00000000000000000000-1.ticket")
	if err := os.WriteFile(dead, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func() gpuWaiterStatus {
		t.Helper()
		var out, errs bytes.Buffer
		cmd := gameIn(t, dir, home, &out, &errs, "gpu-waiters")
		if err := cmd.Run(); err != nil {
			t.Fatalf("query: %v %s", err, errs.String())
		}
		var status gpuWaiterStatus
		if err := json.Unmarshal(out.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		if status.Version != 1 || status.Queue != queue || status.ObservedAt.IsZero() {
			t.Fatalf("bad metadata: %+v", status)
		}
		return status
	}
	if got := run(); got.State != "none" || got.Count == nil || *got.Count != 0 {
		t.Fatalf("empty: %+v", got)
	}
	seat, err := lanes.At(queue, lanes.Machine()).Join(lanes.Of(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if got := run(); got.State != "waiting" || got.Count == nil || *got.Count != 1 {
		t.Fatalf("waiting: %+v", got)
	}
	if err := os.Symlink(dead, filepath.Join(queue, "00000000000000000000-2.ticket")); err != nil {
		t.Fatal(err)
	}
	if got := run(); got.State != "unknown" || got.Count != nil || got.Reason == "" {
		t.Fatalf("ambiguous: %+v", got)
	}
	data, err := os.ReadFile(dead)
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("query mutated ticket: %q %v", data, err)
	}
}
