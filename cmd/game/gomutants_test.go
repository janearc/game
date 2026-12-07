package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestGomutantsEngineOptions(t *testing.T) {
	call, err := parsedCall("mutants", []string{
		"--engine", "gomutants", "--package", "session", "--workers", "2",
		"--integration", "--mutator", "CONDITIONALS_BOUNDARY", "--no-cache",
	})
	if err != nil {
		t.Fatal(err)
	}
	told, err := mutantsAsked(call)
	if err != nil {
		t.Fatal(err)
	}
	if told.engine != gomutantsEngine || !told.noCache {
		t.Fatalf("engine and cache: %+v", told)
	}
	words := gomutantsWords(told, []string{"./session"}, "/tmp/report.json", "off")
	want := []string{"--workers", "2", "--output", "/tmp/report.json",
		"--cache", "off", "--integration", "--only", "CONDITIONALS_BOUNDARY", "./session"}
	if !reflect.DeepEqual(words, want) {
		t.Fatalf("gomutants words = %q, want %q", words, want)
	}

	for _, check := range []struct {
		args []string
		want string
	}{
		{[]string{"--integration"}, "requires --engine gomutants"},
		{[]string{"--engine", "gomutants", "--only", "file:fn"}, "requires --engine game"},
		{[]string{"--engine", "gomutants", "--sample"}, "requires --engine game"},
		{[]string{"--engine", "gomutants", "--timeout", "10s"}, "requires --engine game"},
		{[]string{"--engine", "unknown"}, "--engine wants game or gomutants"},
		{[]string{"--again", "--no-cache"}, "needs a report path"},
	} {
		call, err := parsedCall("mutants", check.args)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mutantsAsked(call); err == nil || !strings.Contains(err.Error(), check.want) {
			t.Errorf("%q: got %v, want %q", check.args, err, check.want)
		}
	}
}

func TestGomutantsScopes(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"session", "x/session"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, mod := range []string{"go.mod", "x/go.mod"} {
		if err := os.WriteFile(filepath.Join(root, mod), []byte("module example.com/test\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	scopes, err := gomutantsScopes(root, []string{"session", "x", "x/session", "session"})
	if err != nil {
		t.Fatal(err)
	}
	want := []gomutantsScope{
		{".", []string{"./session"}},
		{"x", []string{".", "./session"}},
	}
	if !reflect.DeepEqual(scopes, want) {
		t.Fatalf("scopes = %+v, want %+v", scopes, want)
	}
	for _, dir := range []string{"", "../outside", "missing"} {
		if _, err := gomutantsScopes(root, []string{dir}); err == nil {
			t.Errorf("accepted invalid package directory %q", dir)
		}
	}
}

func TestGomutantsReportFormats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	report := gomutantsModuleReport{".", json.RawMessage(`{"go_module":"a","mutants_lived":1}`)}
	if err := writeGomutantsReport(path, []gomutantsModuleReport{report}, false); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(contents)) != string(report.Report) {
		t.Fatalf("single module report = %s", contents)
	}
	report2 := gomutantsModuleReport{"x", json.RawMessage(`{"go_module":"b"}`)}
	if err := writeGomutantsReport(path, []gomutantsModuleReport{report, report2}, true); err != nil {
		t.Fatal(err)
	}
	contents, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var multi struct{ Modules []gomutantsModuleReport }
	if err := json.Unmarshal(contents, &multi); err != nil {
		t.Fatal(err)
	}
	if len(multi.Modules) != 2 || multi.Modules[1].Directory != "x" {
		t.Fatalf("multi-module report = %s", contents)
	}
}

func TestGomutantsSubprocessReportsAndExit(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"clean", `{"go_module":"fixture","mutants_lived":0}`, ""},
		{"survived", `{"go_module":"fixture","mutants_lived":1}`, "1 survived"},
		{"infrastructure", `{"go_module":"fixture","mutants_infra_error":1}`, "1 infrastructure"},
		{"malformed", `{"mutants_lived":0}`, "missing Go module"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			tool := filepath.Join(root, "fake-gomutants")
			// The adapter passes --workers N --output PATH, and runs within the module.
			fixture := "#!/bin/sh\n[ \"$GOWORK\" = off ] && [ \"$3\" = --output ] || exit 3\nprintf '%s\\n' '" + tc.body + "' > \"$4\"\n"
			if err := os.WriteFile(tool, []byte(fixture), 0700); err != nil {
				t.Fatal(err)
			}
			report := filepath.Join(root, "result.json")
			err := runGomutants(t.Context(), tool, root, root, root, []gomutantsScope{{".", []string{"."}}}, mutantArgs{workers: 1, report: report}, io.Discard)
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("result %v, want %q", err, tc.want)
			}
			saved, readErr := os.ReadFile(report)
			if tc.name == "malformed" {
				if !errors.Is(readErr, os.ErrNotExist) {
					t.Fatalf("malformed report published: %v", readErr)
				}
				return
			}
			if readErr != nil || strings.TrimSpace(string(saved)) != tc.body {
				t.Fatalf("saved %s, err %v", saved, readErr)
			}
		})
	}
}

func TestGomutantsInterruptsActiveSubprocess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	tool := filepath.Join(dir, "wait")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nexec sleep 60\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := gomutantsCommand(ctx, dir, io.Discard, tool)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled command succeeded")
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("cancelled command still running")
	}
}
