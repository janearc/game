package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

type gpuWaiterStatus struct {
	Version    int       `json:"version"`
	State      string    `json:"state"`
	Count      *int      `json:"count,omitempty"`
	Queue      string    `json:"queue,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
	Reason     string    `json:"reason,omitempty"`
}

// gpuWaitersVerb reports an observation without tidying or joining the queue.
func gpuWaitersVerb(_ repo.Repo, _ config.Config, call pzm.Call) error {
	if len(call.Args()) != 0 {
		return fmt.Errorf("gpu-waiters takes no arguments")
	}
	status := gpuWaiterStatus{Version: 1, State: "unknown"}
	dir, err := laneFolder(gpuLane)
	if err == nil {
		status.Queue = dir
		var count int
		count, err = lanes.At(dir, lanes.Machine()).Waiters()
		if err == nil {
			status.Count = &count
			status.State = "none"
			if count > 0 {
				status.State = "waiting"
			}
		}
	}
	if err != nil {
		status.Reason = err.Error()
	}
	status.ObservedAt = time.Now().UTC()
	return json.NewEncoder(call.Out()).Encode(status)
}
