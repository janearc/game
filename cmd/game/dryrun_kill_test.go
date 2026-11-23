package main

import (
	"errors"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// errNoHooks is the error a mock git gives when asked where the hooks are.
var errNoHooks = errors.New("no hooks here")

// planningNoHooks is the clone with a mock git that cannot say where the
// hooks are, answers the one read of the GitHub dist with nothing, and
// lets the other reads of this repository through.
func planningNoHooks(t *testing.T, one repo.Repo) repo.Repo {
	t.Helper()
	mock := NewMockRunner(gomock.NewController(t))
	where := []string{"rev-parse", "--git-path", "hooks"}
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Eq(where)).Return("", errNoHooks).AnyTimes()
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		isLsRemote{url: githubDist}).Return("", nil).Times(count.One)
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		readsLocally{}).DoAndReturn(localRun{}.run).AnyTimes()
	return repo.At(one.Dir(), mock)
}

// a guard that cannot be planned is a refusal at the guard, and the plan
// goes on past it.
func TestADryPushWhoseGuardCannotBePlannedRefusesAtGuard(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	said, err := planned(t, planningNoHooks(t, one), dotLines(githubDist),
		pushWays{publish: true})
	if err == nil || !strings.Contains(said, "check: refuses at guard: "+
		errNoHooks.Error()+"\n") ||
		!strings.Contains(said, "check: tag v1 is free here\n") ||
		endOf(said) != "dry run: the push would refuse at guard\n" {
		t.Errorf("went ahead %v, said:\n%s", err, said)
	}
}

// with two refusals the plan says the first, as the push would stop
// there: no --publish for a GitHub dist, then a tag already here.
func TestADryPushNamesTheFirstRefusalAndNotTheLast(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	gitAt(t, one.Dir(), "tag", "v1")
	said, err := planned(t, planningSays(t, one, ""), dotLines(githubDist),
		pushWays{})
	if err == nil || !strings.Contains(said, "refuses at tag: ") ||
		endOf(said) != "dry run: the push would refuse at publish\n" ||
		!strings.Contains(err.Error(), "refuse at publish") {
		t.Errorf("went ahead %v, said:\n%s", err, said)
	}
}

// the plan says why --publish is not a refusal: the dist is a path here,
// or the word was given.
func TestADryPushSaysWhyPublishIsNotNeeded(t *testing.T) {
	one, _, _, local := stickyFixture(t)
	preparedAt(t, one, local)
	said, err := planned(t, one, dotLines(local), pushWays{})
	path := "check: dist is a path on this machine, so --publish is not " +
		"needed\n"
	if err != nil || !strings.Contains(said, path) ||
		strings.Contains(said, "--publish was given") {
		t.Errorf("a path: %v\n%s", err, said)
	}
	said, err = planned(t, planningSays(t, one, ""), dotLines(githubDist),
		pushWays{publish: true})
	if err != nil || !strings.Contains(said, "check: --publish was "+
		"given\n") || strings.Contains(said, "is a path on this machine") {
		t.Errorf("a url: %v\n%s", err, said)
	}
}

// a hook of another verb is not a release hook: the plan lists the
// release hook alone.
func TestADryPushListsOnlyTheReleaseHooks(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	lines := append(dotLines(dist), `hook push :: echo wrong`,
		`hook release :: echo right`)
	said, err := planned(t, one, lines, pushWays{})
	if err != nil || !strings.Contains(said, "): echo right\n") ||
		strings.Contains(said, "echo wrong") {
		t.Errorf("refused %v, said:\n%s", err, said)
	}
}

// --dry-run on a verb that is not release says only what it would run,
// even when its words look like a push.
func TestDryRunOfAnotherVerbWithPushWordsStillOnlySaysItWouldRun(
	t *testing.T) {
	said, errs, code, _ := dryRelease(t, "push", "push", "v1", "--dry-run")
	if code != exitOK || said != "would run game push\n" {
		t.Errorf("exit %d, said %q, errs %q", code, said, errs)
	}
}

// release push without --dry-run is the push, not a plan: this game is
// built by go, so the real push is refused at the stamp, with no plan
// printed.
func TestReleasePushWithoutDryRunIsNotAPlan(t *testing.T) {
	said, errs, code, refs := dryRelease(t, "release", "push", "v1")
	if code == exitOK || strings.Contains(said, "check:") ||
		strings.Contains(said, "dry run") ||
		!strings.Contains(errs, "built by go") || refs != "" {
		t.Errorf("exit %d, said %q, errs %q, dist %q", code, said, errs,
			refs)
	}
}
