package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// the waits of the bare run test, defined here.
const (
	bareWait     = 180 * time.Second // defined here: how long a whole run has
	mixSlowSecs  = 5                 // defined here: the seconds the slow package's suite takes
	mixFastTests = `package fast

import "testing"

func TestCalc(t *testing.T) {
	if Calc(1, 2) != 5 || Calc(3, 4) != 11 {
		t.Fatal("calc")
	}
}
`
)

// mixSource is a function of a few mutants, shared by both packages.
const mixSource = `

func Calc(a, b int) int {
	x := a + b
	y := x * 2
	return y - a
}
`

// mixSlowTest is the slow package's test: it takes mixSlowSecs seconds.
const mixSlowTest = `package slow

import (
	"testing"
	"time"
)

func TestCalc(t *testing.T) {
	time.Sleep(5 * time.Second)
	if Calc(1, 2) != 5 || Calc(3, 4) != 11 {
		t.Fatal("calc")
	}
}
`

// mixTree is a module of two packages: one whose suite is fast and one
// whose suite takes a few seconds, each with the same few mutants.
func mixTree(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod":            "module mix\n\ngo 1.26\n",
		"fast/fast.go":      "package fast" + mixSource,
		"fast/fast_test.go": mixFastTests,
		"slow/slow.go":      "package slow" + mixSource,
		"slow/slow_test.go": mixSlowTest,
	}
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// startBare starts bare game mutants, with no flag, as a child over the
// module in dir, leading a group of its own. the test ends it.
func startBare(t *testing.T, dir string) stoppable {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := stoppable{t: t, out: &bytes.Buffer{}, module: dir}
	run.cmd = exec.Command(self, "mutants")
	run.cmd.Dir = dir
	run.cmd.Env = append(os.Environ(), asMain+"=1",
		"GAME_HOME="+t.TempDir(), "HOME="+t.TempDir(),
		"TMPDIR="+stopPlace(t))
	run.cmd.Stdout, run.cmd.Stderr = run.out, run.out
	run.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := run.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.end)
	return run
}

// snapshot is the outcome files under a module with what each holds and
// when it was written.
type snapshot map[string]struct {
	text string
	when time.Time
}

// keptIn is the outcomes filed under dir.
func keptIn(t *testing.T, dir string) snapshot {
	t.Helper()
	filed := snapshot{}
	for _, path := range outcomeFiles(t, dir) {
		info, err := os.Stat(path)
		body, readErr := os.ReadFile(path)
		if err != nil || readErr != nil {
			t.Fatal(err, readErr)
		}
		filed[path] = struct {
			text string
			when time.Time
		}{string(body), info.ModTime()}
	}
	return filed
}

// the counts the last line gives: filed and reused.
var lineCounts = regexp.MustCompile(`\((\d+) filed, (\d+) reused\)`)

// a bare game mutants, killed partway, leaves every outcome it
// finished, and a second bare game mutants reuses them, says so, runs
// the rest, and finishes having rerun none of the first run's.
func TestABareRunKilledPartwayIsFinishedByTheNextWithoutRerunning(t *testing.T) {
	t.Parallel()
	dir := mixTree(t)
	first := startBare(t, dir)
	first.waitForOutcome()
	if err := syscall.Kill(-first.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	first.cmd.Wait()
	before := keptIn(t, dir)
	if len(before) == 0 {
		t.Fatalf("the killed run left no outcome:\n%s", first.out)
	}
	second := startBare(t, dir)
	ends := make(chan error, 1)
	go func() { ends <- second.cmd.Wait() }()
	select {
	case <-ends:
	case <-time.After(bareWait):
		t.Fatalf("the second run never ended:\n%s", second.out)
	}
	said := second.out.String()
	want := "reused " + strconv.Itoa(len(before)) + ", running "
	if !strings.Contains(said, want) {
		t.Errorf("the second run did not say %q:\n%s", want, said)
	}
	counts := lineCounts.FindStringSubmatch(outcomesLine(said))
	after := keptIn(t, dir)
	if counts == nil || counts[2] != strconv.Itoa(len(before)) ||
		len(after) <= len(before) {
		t.Errorf("the last line %q, %d outcomes then %d:\n%s",
			outcomesLine(said), len(before), len(after), said)
	}
	for path, was := range before {
		if now := after[path]; now.text != was.text ||
			!now.when.Equal(was.when) {
			t.Errorf("the second run touched %s", path)
		}
	}
}
