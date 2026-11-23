package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// measuredRecords reads the only invocation in a test's measurement folder.
func measuredRecords(t *testing.T, dir string) ([]runRecord, string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "game-run-*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("measurement files: %v, %v", files, err)
	}
	info, err := os.Stat(files[0])
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("measurement permissions: %v, %v", info, err)
	}
	body, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var records []runRecord
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		var record runRecord
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		records = append(records, record)
	}
	return records, string(body)
}

func TestRunMeasurementKeepsLifecycleWithoutArguments(t *testing.T) {
	work := cleaned(t, "root", nil)
	dir := t.TempDir()
	program := scripted(t, "exit 0")
	cfg := gamed(t, "run demo . :: "+program,
		"run demo . :: "+program)
	err := runMeasured(work, cfg, "demo", []string{"private-token"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	records, body := measuredRecords(t, dir)
	if strings.Contains(body, "private-token") || strings.Contains(body, program) {
		t.Fatalf("measurement includes a command or argument: %s", body)
	}
	want := []string{"run_begin", "step_begin", "step_end", "step_begin",
		"step_end", "run_end"}
	if len(records) != len(want) {
		t.Fatalf("records: %v", records)
	}
	for i, event := range want {
		if records[i].Event != event || records[i].Version != 1 ||
			records[i].At.IsZero() {
			t.Fatalf("record %d: %+v", i, records[i])
		}
	}
	for _, i := range []int{2, 4} {
		r := records[i]
		if r.WallSeconds == nil || *r.WallSeconds < 0 ||
			r.UserSeconds == nil || r.SystemSeconds == nil ||
			r.ExitCode == nil || *r.ExitCode != 0 || r.Outcome != "succeeded" {
			t.Fatalf("step result: %+v", r)
		}
	}
	if records[5].Outcome != "succeeded" {
		t.Fatalf("run result: %+v", records[5])
	}
}

func TestRunMeasurementKeepsFailureAndStops(t *testing.T) {
	work := cleaned(t, "root", nil)
	dir := t.TempDir()
	failed := scripted(t, "exit 17")
	later := filepath.Join(t.TempDir(), "later")
	next := scripted(t, "touch \""+later+"\"")
	cfg := gamed(t, "run demo . :: "+failed, "run demo . :: "+next)
	err := runMeasured(work, cfg, "demo", nil, dir)
	var exited *exec.ExitError
	if !errors.As(err, &exited) || exited.ExitCode() != 17 {
		t.Fatalf("child error: %v", err)
	}
	records, _ := measuredRecords(t, dir)
	if len(records) != 4 || records[2].Event != "step_end" ||
		records[2].ExitCode == nil || *records[2].ExitCode != 17 ||
		records[2].UserSeconds == nil || records[2].SystemSeconds == nil ||
		records[2].Outcome != "failed" || records[3].Outcome != "failed" {
		t.Fatalf("records: %+v", records)
	}
	if _, err := os.Stat(later); !os.IsNotExist(err) {
		t.Fatalf("the next step ran or could not be checked: %v", err)
	}
}

func TestRunMeasurementDoesNotInventCPUForAChildThatCannotStart(t *testing.T) {
	work := cleaned(t, "root", nil)
	dir := t.TempDir()
	cfg := gamed(t, "run demo . :: /no/such/game-test-command")
	if err := runMeasured(work, cfg, "demo", nil, dir); err == nil {
		t.Fatal("missing child started")
	}
	records, _ := measuredRecords(t, dir)
	if len(records) != 4 || records[2].Outcome != "start_failed" ||
		records[2].ExitCode != nil || records[2].UserSeconds != nil ||
		records[2].SystemSeconds != nil {
		t.Fatalf("records: %+v", records)
	}
}

func TestRunMeasurementFlagKeepsApplicationArguments(t *testing.T) {
	for _, afterName := range []bool{false, true} {
		name := map[bool]string{false: "before name", true: "after name"}[afterName]
		t.Run(name, func(t *testing.T) {
			work := cleaned(t, "root", nil)
			dir := t.TempDir()
			heard := filepath.Join(t.TempDir(), "heard")
			program := scripted(t, "printf '%s' \"$1\" > \""+heard+"\"")
			cfg := gamed(t, "run demo . :: "+program)
			words := []string{"--measure", dir, "demo", "--", "secret"}
			if afterName {
				words = []string{"demo", "--measure", dir, "--", "secret"}
			}
			call := mustCall(t, "run", words)
			if err := runVerb(work, cfg, call); err != nil {
				t.Fatal(err)
			}
			_, body := measuredRecords(t, dir)
			if strings.Contains(body, "secret") {
				t.Fatalf("argument was recorded: %s", body)
			}
			got, err := os.ReadFile(heard)
			if err != nil || string(got) != "secret" {
				t.Fatalf("child received %q, %v", got, err)
			}
		})
	}
}

func TestRunMeasureAfterDashesIsAnApplicationArgument(t *testing.T) {
	call := mustCall(t, "run", []string{"demo", "--", "--measure", "mine"})
	name, args, ok := verbWord(call.Args())
	if !ok || name != "demo" || len(args) != 2 || args[0] != "--measure" ||
		args[1] != "mine" || call.Given("measure") {
		t.Fatalf("name %q, args %v, measured %v", name, args,
			call.Given("measure"))
	}
}
