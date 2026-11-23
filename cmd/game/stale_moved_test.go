package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/janearc/game/internal/keys"
)

// staleRun is check --stale on dir as testedAndFiled runs it, with what
// the tests said given by fake: what it said on out and on errs, and
// its error.
func staleRun(t *testing.T, dir string, fake *goFake) (string, string,
	error) {
	t.Helper()
	fake.says = sayingAllOk
	var out, errs bytes.Buffer
	err := testedAndFiled(dir, staleCfg(t), fake.run, &out, &errs,
		coverAsk{stale: true}, false)
	return out.String(), errs.String(), err
}

// a package skipped as current that changes while the others run fails
// the check, and is named.
func TestStaleFailsWhenASkippedPackageChangedWhileTheOthersRan(
	t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	filedAll(t, dir, staleCfg(t), fake)
	change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
	fake.running = func(dir string, _ []string) {
		change(t, dir, "a/a.go", "package a\n\nvar A = 1\n")
	}
	out, errs, err := staleRun(t, dir, fake)
	want := "check: example.com/m/a was not run as current, and " +
		"changed while the others ran: run check again\n"
	if err == nil || !strings.Contains(errs, want) ||
		strings.Contains(errs, "example.com/m/b was not run") ||
		!strings.Contains(out, "2 current, not run") {
		t.Errorf("%v, said %q and %q", err, out, errs)
	}
}

// anti-test: the package that ran is the one that changes, and the check
// passes: the package is not filed, and none skipped is named.
func TestAntiStalePassesWhenAPackageThatRanChanged(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	filedAll(t, dir, staleCfg(t), fake)
	change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
	fake.running = func(dir string, _ []string) {
		change(t, dir, "c/c.go", "package c\n\nvar C = 2\n")
	}
	_, errs, err := staleRun(t, dir, fake)
	want := "check: not filed: example.com/m/c changed while its " +
		"tests ran\n"
	if err != nil || errs != want {
		t.Errorf("%v, said %q, want %q", err, errs, want)
	}
}

// a skipped package that is gone after the tests is not as it was.
func TestStaleFailsWhenASkippedPackageIsGone(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	filedAll(t, dir, staleCfg(t), fake)
	change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
	fake.running = func(string, []string) {
		fake.packages = strings.ReplaceAll(fake.packages,
			"example.com/m/b", "example.com/m/gone")
	}
	_, errs, err := staleRun(t, dir, fake)
	if err == nil || !strings.Contains(errs, "example.com/m/b was not "+
		"run as current") {
		t.Errorf("%v, said %q", err, errs)
	}
}

// keys that cannot be made after the tests fail a check that skipped
// something, and say why.
func TestStaleFailsWhenItCannotKeyAfterSkipping(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	filedAll(t, dir, staleCfg(t), fake)
	change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
	fake.running = func(string, []string) { fake.packages = "{" }
	_, errs, err := staleRun(t, dir, fake)
	if err == nil || !strings.Contains(errs, "check: 2 packages were "+
		"not run as current, and cannot be checked again: keys after "+
		"the tests: ") || !strings.HasSuffix(errs, ": run check "+
		"again\n") {
		t.Errorf("%v, said %q", err, errs)
	}
}

// anti-test: the same failure to key after the tests, with nothing
// skipped, is the check as it was: it passes.
func TestAntiStalePassesWhenNothingSkippedAndItCannotKeyAfter(
	t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.running = func(string, []string) { fake.packages = "{" }
	_, errs, err := staleRun(t, dir, fake)
	if err != nil || strings.Contains(errs, "not run as current") {
		t.Errorf("%v, said %q", err, errs)
	}
}

// a filing with skipped packages and no way to key again fails, and the
// test run's own error is kept when there is one.
func TestSkippedChangedWithNoWayToKeyAgainFails(t *testing.T) {
	t.Parallel()
	pending := &filing{skipped: []string{"p"},
		keyed: map[string]keys.Key{"p": {Package: "p", Sum: "1"}}}
	var errs bytes.Buffer
	if err := pending.skippedChanged(&errs); err == nil ||
		!strings.Contains(errs.String(), "no way to key again") {
		t.Errorf("%v, said %q", err, errs.String())
	}
	pending.skipped = nil
	errs.Reset()
	if err := pending.skippedChanged(&errs); err != nil ||
		errs.Len() != 0 {
		t.Errorf("nothing skipped: %v, said %q", err, errs.String())
	}
}

// the second keying is made once for filing and for the skipped.
func TestKeyedAgainIsMadeOnce(t *testing.T) {
	t.Parallel()
	var made int
	pending := &filing{again: func() ([]keys.Key, error) {
		made++
		return nil, nil
	}}
	for range 3 {
		if _, err := pending.keyedAgain(); err != nil {
			t.Fatal(err)
		}
	}
	if made != 1 {
		t.Errorf("keyed %d times", made)
	}
}
