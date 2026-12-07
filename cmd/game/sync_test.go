package main

import (
	"bytes"
	"github.com/janearc/game/internal/config"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
	"go.uber.org/mock/gomock"
)

func TestPullFastForwardsFromTheRoad(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	commitFile(t, two, "other.txt", "road\n", "road work")
	gitAt(t, two.Dir(), "push", road, "work")
	want := gitAt(t, two.Dir(), "rev-parse", "HEAD")
	var out bytes.Buffer
	if err := pullRoad(one, cfgFor(t, "", road, ""), &out); err != nil {
		t.Fatal(err)
	}
	if got := gitAt(t, one.Dir(), "rev-parse", "HEAD"); got != want {
		t.Fatalf("HEAD %s; want %s", got, want)
	}
	if !strings.Contains(out.String(), "pull: work is at") {
		t.Fatal(out.String())
	}
	refs := gitAt(t, one.Dir(), "for-each-ref", "--format=%(refname)",
		"refs/game/pull")
	if refs != "" {
		t.Fatalf("temporary refs left behind: %s", refs)
	}
}

func TestPullRefusesDivergence(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	commitFile(t, one, "one.txt", "one", "one")
	before := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	commitFile(t, two, "two.txt", "two", "two")
	gitAt(t, two.Dir(), "push", road, "work")
	if err := pullRoad(one, cfgFor(t, "", road, ""), &bytes.Buffer{}); err == nil {
		t.Fatal("divergent pull succeeded")
	}
	if after := gitAt(t, one.Dir(), "rev-parse", "HEAD"); after != before {
		t.Fatalf("HEAD changed: %s to %s", before, after)
	}
}

func TestPullAndMergeRefuseDirtyTrees(t *testing.T) {
	for _, staged := range []bool{false, true} {
		name := map[bool]string{false: "unstaged", true: "staged"}[staged]
		t.Run(name, func(t *testing.T) {
			one, two, road, _ := stickyFixture(t)
			gitAt(t, two.Dir(), "push", road, "work")
			gitAt(t, one.Dir(), "branch", "other")
			err := os.WriteFile(one.Path("a.txt"), []byte("mine\n"), 0o644)
			if err != nil {
				t.Fatal(err)
			}
			if staged {
				gitAt(t, one.Dir(), "add", "a.txt")
			}
			before := gitAt(t, one.Dir(), "rev-parse", "HEAD")
			err = pullRoad(one, cfgFor(t, "", road, ""), &bytes.Buffer{})
			if err == nil {
				t.Error("pull accepted changes")
			}
			if err := mergeBranch(one, "other", &bytes.Buffer{}); err == nil {
				t.Error("merge accepted changes")
			}
			body, err := os.ReadFile(one.Path("a.txt"))
			if err != nil || string(body) != "mine\n" {
				t.Fatalf("work changed: %q, %v", body, err)
			}
			if after := gitAt(t, one.Dir(), "rev-parse", "HEAD"); after != before {
				t.Fatalf("HEAD changed: %s to %s", before, after)
			}
		})
	}
}

func TestMergeMakesACommitForDivergentBranches(t *testing.T) {
	one, _, _, _ := stickyFixture(t)
	gitAt(t, one.Dir(), "checkout", "-b", "feature")
	commitFile(t, one, "feature.txt", "feature", "feature")
	feature := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	gitAt(t, one.Dir(), "checkout", "work")
	commitFile(t, one, "work.txt", "work", "work")
	work := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	if err := mergeBranch(one, "feature", &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	parents := strings.Fields(gitAt(t, one.Dir(), "rev-list", "--parents",
		"-n", "1", "HEAD"))
	if len(parents) != 3 || parents[1] != work || parents[2] != feature {
		t.Fatalf("merge parents: %v", parents)
	}
}

func TestMergeLeavesConflictsForResolution(t *testing.T) {
	one, _, _, _ := stickyFixture(t)
	gitAt(t, one.Dir(), "checkout", "-b", "feature")
	commitFile(t, one, "a.txt", "feature\n", "feature")
	gitAt(t, one.Dir(), "checkout", "work")
	commitFile(t, one, "a.txt", "work\n", "work")
	before := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	if err := mergeBranch(one, "feature", &bytes.Buffer{}); err == nil {
		t.Fatal("conflicting merge succeeded")
	}
	if after := gitAt(t, one.Dir(), "rev-parse", "HEAD"); after != before {
		t.Fatalf("HEAD changed: %s to %s", before, after)
	}
	got := gitAt(t, one.Dir(), "diff", "--name-only", "--diff-filter=U")
	if got != "a.txt" {
		t.Fatalf("unmerged paths: %q", got)
	}
}

func TestPullAndMergeRefuseDetachedHEAD(t *testing.T) {
	one, _, road, _ := stickyFixture(t)
	gitAt(t, one.Dir(), "checkout", "--detach")
	if err := pullRoad(one, cfgFor(t, "", road, ""), &bytes.Buffer{}); err == nil {
		t.Error("pull accepted detached HEAD")
	}
	if err := mergeBranch(one, "work", &bytes.Buffer{}); err == nil {
		t.Error("merge accepted detached HEAD")
	}
}

func TestMergeRequiresAnExistingLocalBranch(t *testing.T) {
	one, _, _, _ := stickyFixture(t)
	branches := []string{"", "HEAD", "-bad", "no..good", "missing", "origin/main"}
	for _, branch := range branches {
		if err := mergeBranch(one, branch, &bytes.Buffer{}); err == nil {
			t.Errorf("accepted %q", branch)
		}
	}
}

func TestRejectedRoadPushDoesNotClaimSuccess(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	commitFile(t, one, "one.txt", "one", "one")
	gitAt(t, one.Dir(), "push", road, "work")
	commitFile(t, two, "two.txt", "two", "two")
	var out bytes.Buffer
	if err := pushTo(two, &way{road: road}, &out); err == nil {
		t.Fatal("non-fast-forward push succeeded")
	}
	if strings.Contains(out.String(), "pushed") {
		t.Fatalf("reported success: %s", out.String())
	}
}

func TestPullDoesNotUseAnotherFetchHead(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	old := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	gitAt(t, two.Dir(), "push", road, "work")
	commitFile(t, two, "other.txt", "road\n", "road work")
	gitAt(t, two.Dir(), "push", road, "work")
	want := gitAt(t, two.Dir(), "rev-parse", "HEAD")
	git := NewMockRunner(gomock.NewController(t))
	git.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(dir, stdin string, env, args []string) (string, error) {
			out, err := one.Runner().Run(dir, stdin, env, args)
			if err == nil && len(args) > 0 && args[0] == "fetch" {
				err = os.WriteFile(dir+"/.git/FETCH_HEAD",
					[]byte(old+"\t\tbranch 'other'\n"), 0o644)
			}
			return out, err
		}).AnyTimes()
	intercepted := repo.At(one.Dir(), git)
	err := pullRoad(intercepted, cfgFor(t, "", road, ""), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if got := gitAt(t, one.Dir(), "rev-parse", "HEAD"); got != want {
		t.Fatalf("HEAD %s; want road tip %s", got, want)
	}
}

func TestPullRefusesABranchChangedWhileFetching(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, one.Dir(), "branch", "other")
	gitAt(t, two.Dir(), "push", road, "work")
	commitFile(t, two, "road.txt", "road\n", "road")
	gitAt(t, two.Dir(), "push", road, "work")
	before := gitAt(t, one.Dir(), "rev-parse", "other")
	git := NewMockRunner(gomock.NewController(t))
	git.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(dir, stdin string, env, args []string) (string, error) {
			out, err := one.Runner().Run(dir, stdin, env, args)
			if err == nil && len(args) > 0 && args[0] == "fetch" {
				_, err = one.Git("checkout", "-q", "other")
			}
			return out, err
		}).AnyTimes()
	intercepted := repo.At(one.Dir(), git)
	err := pullRoad(intercepted, cfgFor(t, "", road, ""), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "branch changed") {
		t.Fatalf("pull after checkout: %v", err)
	}
	if got := gitAt(t, one.Dir(), "rev-parse", "HEAD"); got != before {
		t.Fatalf("other branch moved from %s to %s", before, got)
	}
}

func TestPullFetchDoesNotUpdateTrackingRefs(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	err := withFetchedBranch(one, "origin", "work", func(string) error {
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := gitAt(t, one.Dir(), "for-each-ref", "--format=%(refname)",
		"refs/remotes/origin/work")
	if got != "" {
		t.Fatalf("fetch updated %s", got)
	}
}

// pullRoad takes this branch's tip from the chosen road, fast-forward only.
func pullRoad(here repo.Repo, cfg config.Config, out io.Writer) error {
	return pullRoadAsked(here, cfg, out, pullAsk{})
}

// mergeBranch lets git make a merge commit and leaves conflicts to resolve.
func mergeBranch(here repo.Repo, branch string, out io.Writer) error {
	return mergeBranchAsked(here, branch, false, out)
}
