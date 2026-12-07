package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlatReleaseRefusesSweepBeforeChecks(t *testing.T) {
	work, _, road, dist := stickyFixture(t)
	const privatePath = "/Us" + "ers/fixture/work"
	const setting = "fixture-value-for-release"
	commitFiles(t, work.Dir(), map[string]string{
		"blocked.txt":  privatePath,
		"credits.txt":  "Fixture Author",
		"excluded.txt": setting,
	})
	dotfile := append([]string{"author Fixture Author", "set KEY " + setting},
		block("x", road, dist)...)
	cfg := loadedAs(t, "x", dotfile, []string{
		"exclude excluded.txt", "target test :: true",
	})
	err := releasePrepare(work, cfg, "v1", releaseCheckAsk{mean: true}, io.Discard,
		testCommit, testBuilt)
	for _, finding := range []string{"machine paths in blocked.txt",
		"the author Fixture Author in credits.txt",
		"a setting's value in excluded.txt"} {
		if err == nil || !strings.Contains(err.Error(), finding) {
			t.Fatalf("release error %v, want %q", err, finding)
		}
	}
	if strings.Contains(err.Error(), privatePath) ||
		strings.Contains(err.Error(), setting) {
		t.Fatalf("sweep disclosed a matched value: %v", err)
	}
	_, err = os.Stat(work.Path("bin", "test.log"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("test target ran before the sweep refused: %v", err)
	}
	if _, err := work.Git("rev-parse", "--verify",
		"refs/game/release/v1"); err == nil {
		t.Fatal("refused release left a prepared ref")
	}
}

func TestFlatReleasePreflightUsesReleaseTree(t *testing.T) {
	work, _, road, dist := stickyFixture(t)
	const privatePath = "/Us" + "ers/fixture/work"
	const licence = "Copyright Fixture Author"
	commitFiles(t, work.Dir(), map[string]string{
		".gitignore":   "bin/\n",
		"TODO.md":      privatePath,
		"private.txt":  privatePath,
		"excluded.txt": privatePath,
		"allowed.txt":  privatePath,
		"LICENSE.txt":  privatePath,
		"COPYING":      licence,
	})
	cfg := cfgWith(t, "Fixture Author", road, dist,
		"omit private.txt", "omit COPYING",
		"exclude excluded.txt", "sweep allow allowed.txt paths",
		"license COPYING", "target test :: true")
	err := releasePrepare(work, cfg, "v1", releaseCheckAsk{}, io.Discard,
		testCommit, testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(work.Path("bin", "test.log")); err != nil {
		t.Fatalf("clean release skipped the test target: %v", err)
	}
	const prepared = "refs/game/release/v1"
	got, err := work.Show(prepared, "LICENSE.txt")
	if err != nil || got != licence {
		t.Fatalf("released licence = %q, %v", got, err)
	}
	for _, path := range []string{"TODO.md", "private.txt", "COPYING"} {
		if _, err := work.Show(prepared, path); err == nil {
			t.Errorf("omitted %s reached the release", path)
		}
	}
	for _, path := range []string{"excluded.txt", "allowed.txt"} {
		if got, err := work.Show(prepared, path); err != nil || got != privatePath {
			t.Errorf("released %s = %q, %v", path, got, err)
		}
	}
}

func TestFlatReleaseResweepsAfterChecks(t *testing.T) {
	work, _, road, dist := stickyFixture(t)
	commitFile(t, work, ".gitignore", "bin/\n", "ignore build output")
	licence := filepath.Join(t.TempDir(), "licence")
	write(t, licence, "Public licence\n")
	t.Setenv("RELEASE_TEST_LICENCE", licence)
	const privatePath = "/Us" + "ers/fixture/work"
	t.Setenv("RELEASE_TEST_LATE_CONTENT", privatePath)
	target := scripted(t, "printf '%s\\n' \"$RELEASE_TEST_LATE_CONTENT\" "+
		"> \"$RELEASE_TEST_LICENCE\"")
	dotfile := append([]string{"license " + licence}, block("x", road, dist)...)
	cfg := loadedAs(t, "x", dotfile, []string{"target test :: " + target})
	err := releasePrepare(work, cfg, "v1", releaseCheckAsk{}, io.Discard,
		testCommit, testBuilt)
	if err == nil || err.Error() != "refused: machine paths in LICENSE.txt" {
		t.Fatalf("release did not refuse the changed licence: %v", err)
	}
	if _, err := work.Git("rev-parse", "--verify",
		"refs/game/release/v1"); err == nil {
		t.Fatal("refused release left a prepared ref")
	}
}

func TestFlatReleaseRefusesDirtyCheckoutBeforeChecks(t *testing.T) {
	for _, state := range []string{"untracked", "unstaged", "staged"} {
		t.Run(state, func(t *testing.T) {
			work, _, road, dist := stickyFixture(t)
			path := "a.txt"
			if state == "untracked" {
				path = "new.txt"
			}
			write(t, work.Path(path), "changed\n")
			if state == "staged" {
				gitAt(t, work.Dir(), "add", path)
			}
			cfg := cfgWith(t, "", road, dist, "target test :: true")
			err := releasePrepare(work, cfg, "v1", releaseCheckAsk{}, io.Discard,
				testCommit, testBuilt)
			if err == nil || !strings.Contains(err.Error(), "the tree is dirty") {
				t.Fatalf("release did not refuse dirty checkout: %v", err)
			}
			_, err = os.Stat(work.Path("bin", "test.log"))
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("test target ran in a dirty checkout: %v", err)
			}
		})
	}
}
