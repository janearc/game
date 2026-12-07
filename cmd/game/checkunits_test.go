package main

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

// the flags ask for the reports, and --html implies --cover.
func TestCoverWantedReadsTheFlags(t *testing.T) {
	t.Parallel()
	for _, each := range []struct {
		args []string
		want coverAsk
	}{
		{nil, coverAsk{}},
		{[]string{"--cover"}, coverAsk{report: true}},
		{[]string{"--html"}, coverAsk{report: true, html: true}},
	} {
		got := coverWanted(mustCall(t, "check", each.args))
		if got != each.want {
			t.Errorf("%v: %+v, want %+v", each.args, got, each.want)
		}
	}
}

// profiles are merged under one mode line, every block kept; profiles
// of two modes are refused.
func TestMergeProfilesKeepsOneModeAndEveryBlock(t *testing.T) {
	t.Parallel()
	got, err := mergeProfiles([]string{"mode: set\nm/a.go:1.1,2.2 1 1\n",
		"mode: set\nm/b.go:1.1,2.2 1 0\nm/c.go:1.1,2.2 1 1\n"})
	want := "mode: set\nm/a.go:1.1,2.2 1 1\nm/b.go:1.1,2.2 1 0\n" +
		"m/c.go:1.1,2.2 1 1\n"
	if err != nil || got != want {
		t.Errorf("merged %q: %v", got, err)
	}
	_, err = mergeProfiles([]string{"mode: set\nm/a.go:1.1,2.2 1 1\n",
		"mode: count\nm/b.go:1.1,2.2 1 1\n"})
	if !errors.Is(err, errProfile) {
		t.Errorf("two modes: %v", err)
	}
	if _, err := mergeProfiles([]string{"no mode\n"}); !errors.Is(err,
		errProfile) {
		t.Errorf("no mode line: %v", err)
	}
}

// anti-tests: a profile not written, or not readable, is the error, and
// tests that wrote none are too.
func TestProfileFilesRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	if _, err := profileFiles(t.TempDir()); !errors.Is(err,
		os.ErrNotExist) {
		t.Errorf("no profile: %v", err)
	}
	dir := tree(t, map[string]string{goProfile: "nonsense\n"})
	if _, err := profileFiles(dir); !errors.Is(err, errProfile) {
		t.Errorf("a bad profile: %v", err)
	}
	bare := &goFake{profiles: map[string]string{}}
	err := tests(t.TempDir(), blankConfig(), bare.run, &bytes.Buffer{}, true, false)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("tests that wrote no profile: %v", err)
	}
}
