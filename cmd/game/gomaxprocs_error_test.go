package main

import (
	"bytes"
	"errors"
	"runtime"
	"testing"
)

func TestHoldProcsRefusesAnEnvironmentFailure(t *testing.T) {
	t.Setenv(procsName, "")
	oldHeld, oldRuntime := procsInForce, runtime.GOMAXPROCS(0)
	t.Cleanup(func() { procsInForce = oldHeld; runtime.GOMAXPROCS(oldRuntime) })
	procsInForce = ""
	setErr := errors.New("cannot set environment")
	err := holdProcsWith(dotted(t, "gomaxprocs 2"), &bytes.Buffer{},
		func(name, value string) error { return setErr })
	if !errors.Is(err, setErr) || procsInForce != "" ||
		runtime.GOMAXPROCS(0) != oldRuntime {
		t.Fatalf("error %v, held %q, runtime %d", err, procsInForce,
			runtime.GOMAXPROCS(0))
	}
}
