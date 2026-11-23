package mutants_test

import (
	"context"
	"github.com/janearc/game/internal/count"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"
)

// startedWhenNoted sends the time the stand-in noted that many pids.
func startedWhenNoted(t *testing.T, stub goStub, many int,
	started chan<- time.Time) {
	for len(stub.pidsOf(t)) < many {
		time.Sleep(standEvery)
	}
	started <- time.Now()
}

// waited runs the one mutant of Hello. It says how long the run lasted from
// the mutant ending. With hold the mutant leaves a child on the output.
func waited(t *testing.T, hold bool) time.Duration {
	t.Helper()
	placed(t)
	stub := stubGo(t)
	// The test is about go test's output, not the cost of compiling Go's
	// standard library into this run's empty cache.
	stub.keep(t, "no-warm", "")
	root := fixture(t, "")
	stub.answer(t, count.One, "ok\n", count.Nothing)
	if hold {
		holdFor := secondsHeld(t, "wait-delay-hold-seconds")
		seconds := int(holdFor.Seconds())
		stub.keep(t, "hold.2", strconv.Itoa(seconds))
	}
	files, _ := disk(t)
	started := make(chan time.Time, count.One)
	if hold {
		go startedWhenNoted(t, stub, wantPids, started)
	}
	only := regexp.MustCompile(`tiny\.go:Hello`)
	opts := askFor(count.One, secondsHeld(t, "test-timeout-seconds"))
	_, err := runBefore(t, context.Background(), root,
		opts.OnlyWhere(only).Writing(files))
	returned := time.Now()
	if err != nil {
		t.Fatal(err)
	}
	if !hold {
		// The stub writes this immediately before it exits, so its time
		// excludes discovery and warmup and cannot follow the run's return.
		info, err := os.Stat(filepath.Join(stub.dir, "finished.2"))
		if err != nil {
			t.Fatalf("the mutant test did not finish: %v", err)
		}
		if info.ModTime().After(returned) {
			t.Fatal("the mutant's exit marker is later than the run")
		}
		return returned.Sub(info.ModTime())
	}
	select {
	case noted := <-started:
		return returned.Sub(noted)
	case <-time.After(byTheSecond):
		t.Fatal("the stand-in never reached the mutant test")
	}
	return count.Nothing
}

// TestAGoTestThatLeavesItsOutputHeldIsLetGoOfAfterFiveSeconds: not before
// five, and before the child holding the output lets go of it by itself.
// That the delay is five and not six is held by value, in
// waitdelay_internal_test.go: a clock on a loaded machine cannot say.
func TestAGoTestThatLeavesItsOutputHeldIsLetGoOfAfterFiveSeconds(t *testing.T) {
	took := waited(t, true)
	delay := secondsHeld(t, "wait-delay-seconds")
	hold := secondsHeld(t, "wait-delay-hold-seconds")
	slack := millisHeld(t, "wait-delay-slack-millis")
	if took < delay-slack {
		t.Errorf("let go of after %v, before the %v it is given", took, delay)
	}
	if took > hold-slack {
		t.Errorf("let go of after %v, as late as the %v the output is held",
			took, hold)
	}
}

// TestAGoTestThatLeavesNothingHeldIsNotMadeToWait: it ends at once.
func TestAGoTestThatLeavesNothingHeldIsNotMadeToWait(t *testing.T) {
	took := waited(t, false)
	delay := secondsHeld(t, "wait-delay-seconds")
	slack := millisHeld(t, "wait-delay-slack-millis")
	if took > delay-slack {
		t.Errorf("the run took %v with nothing held, near the %v delay",
			took, delay)
	}
}
