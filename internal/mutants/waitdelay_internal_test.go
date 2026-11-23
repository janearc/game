package mutants

import (
	"fmt"
	"testing"
	"time"
)

// notTheDelayHeld is the complaint that a delay is not the one held, or
// nothing where it is.
func notTheDelayHeld(delay, held time.Duration) string {
	if delay == held {
		return ""
	}
	return fmt.Sprintf("the wait delay is %v, and %v is held", delay, held)
}

// delayHeld is the wait delay the numbers hold, as a duration.
func delayHeld(t *testing.T) time.Duration {
	t.Helper()
	return time.Duration(numberHeld(t, "wait-delay-seconds")) * time.Second
}

// TestTheWaitDelayIsTheFiveSecondsHeld: the delay go test is given to let
// go of its output is the number held, to the second. The timed test
// cannot tell five from six on a slow machine, and this can.
func TestTheWaitDelayIsTheFiveSecondsHeld(t *testing.T) {
	if said := notTheDelayHeld(waitDelay, delayHeld(t)); said != "" {
		t.Error(said)
	}
}

// TestADelayASecondLongerIsNotTheOneHeld: six is told from five.
func TestADelayASecondLongerIsNotTheOneHeld(t *testing.T) {
	held := delayHeld(t)
	if notTheDelayHeld(held+time.Second, held) == "" {
		t.Error("a delay a second past the one held was taken for it")
	}
}
