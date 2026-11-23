package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentHelpIncludesGeneratedFactsAndBrief(t *testing.T) {
	dir := t.TempDir()
	// Help must not load the deliberately invalid project configuration.
	config := filepath.Join(dir, ".game")
	if err := os.WriteFile(config, []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var generated, generatedErr bytes.Buffer
	tool := gameTool(pzmInvocation{dir: dir, whose: dir, home: dir})
	code := tool.RunWith([]string{"--agent-help"}, strings.NewReader(""),
		&generated, &generatedErr)
	if code != exitOK {
		t.Fatalf("generated help: %d: %s", code, generatedErr.String())
	}
	flags := []string{"--agent-help", "--agent-help=true",
		"--help-claude", "--help-claude=true"}
	for _, flag := range flags {
		var out, errs bytes.Buffer
		code := runPzm([]string{flag}, dir, dir, dir,
			strings.NewReader(""), &out, &errs)
		if code != exitOK || errs.Len() != 0 {
			t.Fatalf("%s: %d: %s", flag, code, errs.String())
		}
		if out.String() != generated.String()+agentBrief {
			t.Errorf("%s did not preserve the facts and append the briefing", flag)
		}
		wants := []string{"facts check:", "game check formats Go files",
			"--publish --dry-run", "before retrying"}
		for _, want := range wants {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s lacks %q", flag, want)
			}
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != ".game" {
		t.Errorf("help changed its directory: %v, %v", entries, err)
	}
}

func TestAgentHelpDoesNotInterceptChildArguments(t *testing.T) {
	for _, flag := range []string{"--agent-help", "--help-claude"} {
		var out, errs bytes.Buffer
		dir := t.TempDir()
		config := filepath.Join(dir, ".game")
		line := []byte("run sample . :: /bin/sh capture.sh\n")
		if err := os.WriteFile(config, line, 0o600); err != nil {
			t.Fatal(err)
		}
		script := filepath.Join(dir, "capture.sh")
		body := []byte("printf '%s' \"$1\" > captured\n")
		if err := os.WriteFile(script, body, 0o600); err != nil {
			t.Fatal(err)
		}
		args := []string{"run", "sample", "--", flag}
		code := runPzm(args, dir, dir, dir, strings.NewReader(""),
			&out, &errs)
		captured, err := os.ReadFile(filepath.Join(dir, "captured"))
		if code != exitOK || err != nil || string(captured) != flag ||
			strings.Contains(out.String(), "game for agents") {
			t.Errorf("%v: %d, out %q, stderr %q, captured %q, err %v",
				args, code, out.String(), errs.String(), captured, err)
		}
	}
	var out, errs bytes.Buffer
	dir := t.TempDir()
	runPzm([]string{"--", "--agent-help"}, dir, dir, dir,
		strings.NewReader(""), &out, &errs)
	if strings.Contains(out.String(), "game for agents") {
		t.Errorf("a word after -- was treated as help: %q", out.String())
	}
}

func TestCheckFactAndDryRunMatchFormatting(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "example.go")
	original := []byte("package example\nfunc f( ) {}\n")
	if err := os.WriteFile(file, original, 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := runPzm([]string{"check", "--dry-run"}, dir, dir, dir,
		strings.NewReader(""), &out, &errs)
	got, err := os.ReadFile(file)
	if code != exitOK || err != nil || !bytes.Equal(got, original) ||
		!strings.Contains(out.String(), "would run game check") {
		t.Fatalf("check dry run: %d, out %q, stderr %q, file %q, err %v",
			code, out.String(), errs.String(), got, err)
	}
	for _, verb := range pzmVerbs() {
		if verb.name == "check" {
			if !verb.facts.WritesAnything() {
				t.Fatal("check is incorrectly described as read-only")
			}
			return
		}
	}
	t.Fatal("check is missing")
}

type failingBriefWriter struct{}

func (failingBriefWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("game for agents")) {
		return 0, errors.New("closed")
	}
	return len(p), nil
}

func TestAgentHelpReportsAnUnwritableBrief(t *testing.T) {
	var errs bytes.Buffer
	dir := t.TempDir()
	code := runPzm([]string{"--agent-help"}, dir, dir, dir,
		strings.NewReader(""), failingBriefWriter{}, &errs)
	if code != exitUsage || !strings.Contains(errs.String(), "writing agent help") {
		t.Fatalf("exit %d, stderr %q", code, errs.String())
	}
}
