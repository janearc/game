package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
)

// redirects must be refused before a release touches Git or hooks.
func TestReleaseRefusesRedirectBeforeGitOrHooks(t *testing.T) {
	one, other, road, dist := stickyFixture(t)
	cfg := cfgFor(t, "ada", road, dist)
	hooks := filepath.Join(t.TempDir(), "hooks")
	gitAt(t, other.Dir(), "config", "core.hooksPath", hooks)
	beforeOne := gitAt(t, one.Dir(), "show-ref")
	beforeOther := gitAt(t, other.Dir(), "show-ref")
	options := release.For("x", dist, "v1")
	for _, test := range []struct {
		name string
		run  func() error
	}{
		{"prepare", func() error {
			return releasePrepare(one, cfg, "v1", releaseCheckAsk{}, io.Discard,
				testCommit, testBuilt)
		}},
		{"stack", func() error {
			return releaseStack(one, cfg, "v1", "dist", releaseCheckAsk{}, io.Discard,
				testCommit, testBuilt)
		}},
		{"push", func() error {
			return releasePushVia(one, cfg, "v1", pushWays{}, hubFor(t),
				io.Discard, testCommit, testBuilt)
		}},
		{"dry-run", func() error {
			return releasePlan(one, cfg, "v1", pushWays{}, nil, io.Discard,
				testCommit, testBuilt)
		}},
		{"prepare API", func() error {
			_, err := release.Prepare(one, options)
			return err
		}},
		{"diff API", func() error {
			_, err := release.Diff(one, options)
			return err
		}},
		{"below API", func() error {
			_, err := release.Below(one, options)
			return err
		}},
		{"stack API", func() error {
			_, err := release.Stack(one, options, nil)
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("GIT_DIR", filepath.Join(other.Dir(), ".git"))
			if err := test.run(); err == nil ||
				!strings.Contains(err.Error(), "GIT_DIR") {
				t.Fatalf("expected refusal for GIT_DIR; got %v", err)
			}
		})
	}
	t.Run("injected hook config", func(t *testing.T) {
		t.Setenv("GIT_CONFIG_COUNT", "2")
		t.Setenv("GIT_CONFIG_KEY_1", "core.hooksPath")
		t.Setenv("GIT_CONFIG_VALUE_1", hooks)
		if err := releasePushVia(one, cfg, "v1", pushWays{}, hubFor(t),
			io.Discard, testCommit, testBuilt); err == nil ||
			!strings.Contains(err.Error(), "core.hooksPath") {
			t.Fatalf("expected injected config refusal; got %v", err)
		}
	})
	if _, err := os.Stat(hooks); !os.IsNotExist(err) {
		t.Fatalf("other repository hooks touched: %v", err)
	}
	if got := gitAt(t, one.Dir(), "show-ref"); got != beforeOne {
		t.Fatalf("source refs changed: %s", got)
	}
	if got := gitAt(t, other.Dir(), "show-ref"); got != beforeOther {
		t.Fatalf("other refs changed: %s", got)
	}
	if got := gitAt(t, dist, "for-each-ref"); got != "" {
		t.Fatalf("dist refs changed: %s", got)
	}
}
