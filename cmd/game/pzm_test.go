package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
	pv "github.com/janearc/puzzlemouth/verb"
)

func TestGameToolDeclarationsAreSound(t *testing.T) {
	invocation := pzmInvocation{dir: t.TempDir(), whose: t.TempDir(), home: t.TempDir()}
	if err := gameTool(invocation).Check(); err != nil {
		t.Fatal(err)
	}
}

// capturedCall is the call a verb was run with.
type capturedCall struct {
	call pzm.Call
	ran  bool
}

func (captured *capturedCall) run(_ repo.Repo, _ config.Config, call pzm.Call) error {
	captured.call, captured.ran = call, true
	return nil
}

func captureToolAt(
	t *testing.T,
	invocation pzmInvocation,
	name string,
	captured *capturedCall,
) *pzm.Tool {
	t.Helper()
	for _, described := range pzmVerbs() {
		if described.name != name {
			continue
		}
		described.do = captured.run
		tool := pzm.New("game", "test", "", "", "", "")
		declared := declaredPzmVerb{invocation: invocation, described: described}
		flags := make([]pzm.Flag, count.Nothing, len(described.flags))
		for _, flag := range described.flags {
			flags = append(flags, flag.declare())
		}
		tool.Verb(pv.Name(described.name), pv.NoShort, "captures arguments",
			"page", "Example_capture", described.facts, declared.run, flags...)
		return tool
	}
	t.Fatalf("no verb %q", name)
	return nil
}

func TestPzmTakesReleaseFlagsBeforeOrAfterItsWords(t *testing.T) {
	for _, args := range [][]string{
		{"release", "stack", "v1", "-from", "road", "-i-mean-it"},
		{"release", "-from", "road", "-i-mean-it", "stack", "v1"},
		{"release", "stack", "-i-mean-it", "v1", "--from=road"},
	} {
		captured := &capturedCall{}
		invocation := pzmInvocation{dir: t.TempDir(), whose: t.TempDir(), home: t.TempDir()}
		tool := captureToolAt(t, invocation, "release", captured)
		var out, errs bytes.Buffer
		code := tool.RunWith(args, strings.NewReader(""), &out, &errs)
		if code != exitOK {
			t.Fatalf("%q: pzm exit %d: %s", args, code, errs.String())
		}
		call := captured.call
		if !slices.Equal(call.Args(), []string{"stack", "v1"}) ||
			call.Value("from") != "road" || !call.On("i-mean-it") {
			t.Fatalf("%q: words %q, from %q, i-mean-it %v", args,
				call.Args(), call.Value("from"), call.On("i-mean-it"))
		}
	}
}

func TestPzmPropagatesConfigFailure(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "game", "config")
	if err := os.MkdirAll(path, os.FileMode(0o755)); err != nil {
		t.Fatal(err)
	}
	invocation := pzmInvocation{dir: t.TempDir(), whose: home, home: home}
	captured := &capturedCall{}
	tool := captureToolAt(t, invocation, "check", captured)
	var out, errs bytes.Buffer
	code := tool.RunWith([]string{"check"}, strings.NewReader(""), &out, &errs)
	if code != exitFailed || captured.ran {
		t.Fatalf("config failure: code %d, ran %v", code, captured.ran)
	}
}

func TestPzmPropagatesSettleFailure(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, ".config", "game", "config"),
		"project sample\n")
	write(t, filepath.Join(dir, ".game"), "name sample\nneeds TOKEN a test\n")
	t.Setenv("TOKEN", "")
	invocation := pzmInvocation{dir: dir, whose: home, home: home}
	captured := &capturedCall{}
	tool := captureToolAt(t, invocation, "build", captured)
	var out, errs bytes.Buffer
	code := tool.RunWith([]string{"build"}, strings.NewReader(""), &out, &errs)
	if code != exitFailed || captured.ran || !strings.Contains(errs.String(), "set NAME value") {
		t.Fatalf("settle failure: code %d, ran %v, error %q", code, captured.ran, errs.String())
	}
}

// anti-tests: pzm refuses what no verb declares or what it cannot read,
// says why in its own words, and nothing runs. exit 2 is pzm's.
func TestPzmRefusesWhatNoVerbTakes(t *testing.T) {
	for args, want := range map[string]string{
		"lint --bogus":         "unknown flag: --bogus",
		"clean --cache=yes":    "a switch takes no value",
		"patch --from":         "flag needs an argument: --from",
		"lint --count --count": "it is given twice",
	} {
		var out, errs bytes.Buffer
		code := runPzm(strings.Fields(args), t.TempDir(), t.TempDir(),
			t.TempDir(), strings.NewReader(""), &out, &errs)
		if code != exitUsage || out.Len() != count.Nothing ||
			!strings.Contains(errs.String(), want) {
			t.Errorf("game %s: exit %d, out %q, errs %q", args, code,
				out.String(), errs.String())
		}
	}
}

func TestHistoryReachesOutsideMachine(t *testing.T) {
	found := false
	for _, described := range pzmVerbs() {
		if described.name != "history" {
			continue
		}
		found = true
		if !strings.Contains(described.facts.String(), "outside") {
			t.Fatalf("history facts are %q", described.facts.String())
		}
	}
	if !found {
		t.Fatal("history is not declared")
	}
}

func TestPzmDryRunWritesNothing(t *testing.T) {
	for _, described := range pzmVerbs() {
		if !described.facts.WritesAnything() {
			continue
		}
		// convert says each file it would write, which wants a .game;
		// TestConvertVerbDryRunWritesNothing holds it to writing none
		if described.name == "convert" {
			continue
		}
		// ready is a preview already and says so, not "would run";
		// TestReadyHelpAndDryRunExplainThePreview holds what it says
		if described.name == "ready" {
			continue
		}
		args := []string{described.name, "--dry-run"}
		if described.name == "release" {
			// release wants a tag, and refuses a dry run without one
			args = []string{"release", "v1", "--dry-run"}
		}
		var out, errs bytes.Buffer
		code := runPzm(args, t.TempDir(), t.TempDir(), t.TempDir(),
			strings.NewReader(""), &out, &errs)
		if code != exitOK || out.String() != "would run game "+described.name+"\n" {
			t.Fatalf("%s dry run: code %d, out %q, errs %q",
				described.name, code, out.String(), errs.String())
		}
	}
}

func TestMutantsCompatibilityPreservesFlagValues(t *testing.T) {
	for _, tc := range []struct {
		args          []string
		given         bool
		again, report string
	}{
		{[]string{"mutants", "--again", "--workers", "1"}, true, "", ""},
		{[]string{"mutants", "-again", "report.txt"}, true, "report.txt", ""},
		{[]string{"mutants", "--again=-report.txt"}, true, "-report.txt", ""},
		{[]string{"mutants", "--report", "--again"}, false, "", "--again"},
	} {
		var out, errs bytes.Buffer
		captured := &capturedCall{}
		invocation := pzmInvocation{dir: t.TempDir(), whose: t.TempDir(), home: t.TempDir()}
		tool := captureToolAt(t, invocation, "mutants", captured)
		if code := tool.RunWith(tc.args, nil, &out, &errs); code != exitOK || !captured.ran {
			t.Fatalf("%q: exit %d, %s", tc.args, code, errs.String())
		}
		call := captured.call
		if call.Given("again") != tc.given || call.Value("again") != tc.again || call.Value("report") != tc.report {
			t.Errorf("%q: again=%v:%q report=%q", tc.args, call.Given("again"), call.Value("again"), call.Value("report"))
		}
	}
}
