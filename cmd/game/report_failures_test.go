package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportUnrunAndCloseFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report")
	report, err := openReport(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := report.unrun(errors.New("lane unavailable")); err != nil {
		t.Fatal(err)
	}
	if err := report.close(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "not run: lane unavailable") {
		t.Fatalf("report %q, error %v", body, err)
	}
	if err := report.unrun(errors.New("another failure")); err == nil {
		t.Fatal("writing to a closed report must fail")
	}
	if err := report.close(); err == nil {
		t.Fatal("closing a closed report must fail")
	}
	if err := (&reportFile{}).unrun(errors.New("no report requested")); err != nil {
		t.Fatal(err)
	}
}
