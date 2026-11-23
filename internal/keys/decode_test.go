package keys

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDecodeReadsObjectsOneAfterAnother(t *testing.T) {
	t.Parallel()
	in := `{"ImportPath":"a","Module":{"Path":"m","Main":true}}` + "\n" +
		`{"ImportPath":"b","GoFiles":["b.go"]}`
	got, err := decode(strings.NewReader(in))
	if err != nil || len(got) != 2 || got[1].GoFiles[0] != "b.go" {
		t.Errorf("decoded %v, %v", got, err)
	}
	if !got[0].Module.Main {
		t.Error("a module's main was not read")
	}
}

func TestDecodeRefusesWhatIsNotJSON(t *testing.T) {
	t.Parallel()
	if _, err := decode(strings.NewReader("{ImportPath")); err == nil {
		t.Error("decoded what go did not write")
	}
}

// decodeChild is the variable that makes this test binary decode one
// input and exit, as a child of the test that asked: what is decoded
// is its value.
const decodeChild = "KEYS_TEST_DECODE_CHILD"

// the inputs a child decodes, by what the parent calls them.
var decodeInputs = map[string]string{
	"bad":  "{ImportPath",
	"good": `{"ImportPath":"a"}`,
}

// the exit statuses a child says what happened by.
const (
	childRefused  = 0
	childRead     = 10
	childRunaway  = 3
	childNotMatch = 4
)

// asAChild decodes the input it was told to and exits by what came of
// it. A decode that keeps going on what it cannot read grows without
// end, so a watch exits the child before that is more than a small
// heap: the loop is a failure the parent can see, not a test run that
// never ends.
func TestDecodeAsAChild(t *testing.T) {
	which := os.Getenv(decodeChild)
	if which == "" {
		t.Skip("run by the tests that start it")
	}
	go func() {
		for {
			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)
			if mem.HeapAlloc > 64<<20 {
				os.Exit(childRunaway)
			}
			time.Sleep(time.Millisecond)
		}
	}()
	_, err := decode(strings.NewReader(decodeInputs[which]))
	switch {
	case err != nil && which == "bad":
		os.Exit(childRefused)
	case err == nil && which == "good":
		os.Exit(childRead)
	}
	os.Exit(childNotMatch)
}

// decodeIn is the exit status of a child that decodes the named input.
func decodeIn(t *testing.T, which string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0],
		"-test.run=^TestDecodeAsAChild$")
	cmd.Env = append(os.Environ(), decodeChild+"="+which)
	err := cmd.Run()
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("child %s: %v", which, err)
	}
	return exit.ExitCode()
}

// what go did not write is refused, and the decode ends: a decode that
// is given the same error again and again would not.
func TestDecodeEndsOnWhatIsNotJSON(t *testing.T) {
	t.Parallel()
	if got := decodeIn(t, "bad"); got != childRefused {
		t.Errorf("a child decoding bad json exited %d, want %d", got,
			childRefused)
	}
}

// the anti-test: what go wrote is read by the same child.
func TestAntiDecodeEndsOnJSONToo(t *testing.T) {
	t.Parallel()
	if got := decodeIn(t, "good"); got != childRead {
		t.Errorf("a child decoding json exited %d, want %d", got,
			childRead)
	}
}
