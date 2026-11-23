package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// procsName is the variable go reads for how many processors to use, and
// from which go's -p and go test's -parallel take their defaults.
const procsName = "GOMAXPROCS"

// procsInForce is the `GOMAXPROCS` game holds what it starts to, as the
// number in the environment, or empty when the dotfile sets no limit.
//
//ninja:vow decoy set once by holdProcs; a test sets it as a run finds it
var procsInForce string

// holdProcs holds `GOMAXPROCS` to the dotfile's limit, for game itself
// and for every process it starts, which inherit the environment.
//
// A caller's value above the limit is lowered to it, and one that is no
// whole number of at least one is replaced by it; either is said once on
// errs. A caller's value at or below the limit is kept.
//
// With no limit set it does nothing.
func holdProcs(cfg config.Config, errs io.Writer) error {
	return holdProcsWith(cfg, errs, os.Setenv)
}

// holdProcsWith applies the limit through the given environment setter.
func holdProcsWith(cfg config.Config, errs io.Writer,
	setenv func(string, string) error) error {
	limit := cfg.Gomaxprocs()
	if !count.Positive(limit) {
		return nil
	}
	held := limit
	if caller := os.Getenv(procsName); caller != "" {
		held = callersProcs(caller, limit, errs)
	}
	value := strconv.Itoa(held)
	if err := setenv(procsName, value); err != nil {
		return fmt.Errorf("gomaxprocs: set %s: %w", procsName, err)
	}
	procsInForce = value
	runtime.GOMAXPROCS(held)
	return nil
}

// callersProcs is the number to hold to when the caller's environment
// already has `GOMAXPROCS`: the caller's own when it is a whole number of
// at least one and no more than the limit, and the limit, said on errs,
// when it is not.
func callersProcs(caller string, limit int, errs io.Writer) int {
	asked, err := strconv.Atoi(caller)
	if err == nil && count.Positive(asked) && asked <= limit {
		return asked
	}
	fmt.Fprintf(errs, "gomaxprocs: %s was %s; your game config holds "+
		"it to %d\n", procsName, caller, limit)
	return limit
}
