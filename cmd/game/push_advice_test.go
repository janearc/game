package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
	"go.uber.org/mock/gomock"
)

// A real rejected push tells the operator how to inspect the same road
// without changing either branch or reporting a successful push.
func TestPushOfDivergedRoadSuggestsPreview(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	commitFile(t, one, "one.txt", "one", "one")
	gitAt(t, one.Dir(), "push", road, "work")
	commitFile(t, two, "two.txt", "two", "two")
	before := gitAt(t, two.Dir(), "rev-parse", "HEAD")
	remote := gitAt(t, one.Dir(), "ls-remote", "--heads", road, "refs/heads/work")
	var out bytes.Buffer
	err := pushTo(two, &way{road: road}, &out)
	if err == nil {
		t.Fatal("the diverged push succeeded")
	}
	for _, want := range []string{"game pull preview",
		"game pull merge --expect <road-commit>",
		"--expect-head <local-commit>", "same road"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q: %v", want, err)
		}
	}
	if strings.Contains(out.String(), "pushed") {
		t.Fatalf("reported a successful push: %s", out.String())
	}
	if got := gitAt(t, two.Dir(), "rev-parse", "HEAD"); got != before {
		t.Fatalf("local HEAD changed: %s to %s", before, got)
	}
	if got := gitAt(t, one.Dir(), "ls-remote", "--heads", road,
		"refs/heads/work"); got != remote {
		t.Fatalf("road changed: %s to %s", remote, got)
	}
}

// A local pre-push hook can print text that looks like Git's porcelain.
// That text gets only preview advice; it cannot trigger a fetch or merge.
func TestSpoofedPushStatusOnlySuggestsPreview(t *testing.T) {
	one, _, road, _ := stickyFixture(t)
	gitAt(t, one.Dir(), "push", road, "work")
	before := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	remote := gitAt(t, one.Dir(), "ls-remote", "--heads", road, "refs/heads/work")
	hooks := t.TempDir()
	gitAt(t, one.Dir(), "config", "core.hooksPath", hooks)
	hook := filepath.Join(hooks, "pre-push")
	script := "#!/bin/sh\nprintf '!\\trefs/heads/work:refs/heads/work\\t" +
		"[rejected] (non-fast-forward)\\n'\nexit 1\n"
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	err := pushTo(one, &way{road: road}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "push output reports") ||
		!strings.Contains(err.Error(), "game pull preview") {
		t.Fatalf("hook refusal: %v", err)
	}
	if got := gitAt(t, one.Dir(), "rev-parse", "HEAD"); got != before {
		t.Fatalf("local HEAD changed: %s to %s", before, got)
	}
	if got := gitAt(t, one.Dir(), "ls-remote", "--heads", road,
		"refs/heads/work"); got != remote {
		t.Fatalf("road changed: %s to %s", remote, got)
	}
}

// When the road commit is not yet in the local object store, Git says
// fetch first rather than non-fast-forward; it still names this exact ref.
func TestPushFetchFirstSuggestsPreview(t *testing.T) {
	one, _, road, _ := stickyFixture(t)
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(dir, stdin string, env, args []string) (string, error) {
			if len(args) > 0 && args[0] == "push" {
				return "!\trefs/heads/work:refs/heads/work\t[rejected] (fetch first)\n", errors.New("rejected")
			}
			return one.Runner().Run(dir, stdin, env, args)
		}).AnyTimes()
	err := pushTo(repo.At(one.Dir(), mock), &way{road: road}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "game pull preview") {
		t.Fatalf("fetch-first refusal: %v", err)
	}
}

// A failed authentication, hook, or different branch must not be guessed
// to mean that this branch needs a merge.
func TestPushOtherFailuresDoNotSuggestMerging(t *testing.T) {
	for _, each := range []struct{ name, stdout, failure string }{
		{"authentication", "", "Permission denied (publickey)"},
		{"hook", "!\trefs/heads/work:refs/heads/work\t[remote rejected] (pre-receive hook declined)\n", "remote hook refused"},
		{"other branch", "!\trefs/heads/other:refs/heads/other\t[rejected] (non-fast-forward)\n", "another ref was rejected"},
	} {
		t.Run(each.name, func(t *testing.T) {
			one, _, road, _ := stickyFixture(t)
			mock := NewMockRunner(gomock.NewController(t))
			mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(dir, stdin string, env, args []string) (string, error) {
					if len(args) > 0 && args[0] == "push" {
						return each.stdout, errors.New(each.failure)
					}
					return one.Runner().Run(dir, stdin, env, args)
				}).AnyTimes()
			intercepted := repo.At(one.Dir(), mock)
			err := pushTo(intercepted, &way{road: road}, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), each.failure) {
				t.Fatalf("lost the push failure: %v", err)
			}
			if strings.Contains(err.Error(), "game pull preview") {
				t.Fatalf("incorrect merge advice: %v", err)
			}
		})
	}
}
