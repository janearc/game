package release_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/release"
	"github.com/janearc/game/internal/repo"
)

type beforeReleasePush struct {
	base   repo.Runner
	before func() error
}

func (r beforeReleasePush) Run(
	dir, stdin string, env, args []string,
) (string, error) {
	if len(args) > 0 && args[0] == "push" {
		if err := r.before(); err != nil {
			return "", err
		}
	}
	return r.base.Run(dir, stdin, env, args)
}

func TestLeaseRefusesMainDeletedAfterRead(t *testing.T) {
	work, dist := fixture(t)
	released(t, work, dist)
	committed(t, work, "next.txt", "next\n")
	opts := release.For("x", dist, "v2").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, opts); err != nil {
		t.Fatal(err)
	}
	runner := beforeReleasePush{base: repo.Exec(), before: func() error {
		args := []string{"update-ref", "-d", "refs/heads/main"}
		_, err := repo.Exec().Run(dist, "", nil, args)
		return err
	}}
	if _, err := release.Push(repo.At(work.Dir(), runner), opts); err == nil {
		t.Fatal("accepted concurrently deleted main")
	}
	refs, err := work.Raw("ls-remote", "--refs", "--", dist,
		"refs/heads/main", "refs/tags/v2")
	if err != nil || refs != "" {
		t.Fatalf("dist changed: %q, %v", refs, err)
	}
}

func TestLeaseRefusesReleaseBranchCreatedAfterRead(t *testing.T) {
	work, dist := fixture(t)
	released(t, work, dist)
	parent, err := work.RemoteMain(dist)
	if err != nil {
		t.Fatal(err)
	}
	committed(t, work, "next.txt", "next\n")
	opts := release.For("x", dist, "v2").Swept(sworn, nil, nil).
		ToBranch("release/v2")
	if _, err := release.Prepare(work, opts); err != nil {
		t.Fatal(err)
	}
	runner := beforeReleasePush{base: repo.Exec(), before: func() error {
		args := []string{"update-ref", "refs/heads/release/v2", parent}
		_, err := repo.Exec().Run(dist, "", nil, args)
		return err
	}}
	if _, err := release.Push(repo.At(work.Dir(), runner), opts); err == nil {
		t.Fatal("overwrote a concurrently created branch")
	}
	refs, err := work.Git("ls-remote", "--refs", "--", dist,
		"refs/heads/release/v2", "refs/tags/v2")
	if err != nil ||
		!strings.Contains(refs, parent+"\trefs/heads/release/v2") ||
		strings.Contains(refs, "refs/tags/v2") {
		t.Fatalf("unexpected dist refs: %q, %v", refs, err)
	}
}

func TestReleaseRefusesMainDeletedBeforeRead(t *testing.T) {
	work, dist := fixture(t)
	released(t, work, dist)
	committed(t, work, "next.txt", "next\n")
	opts := release.For("x", dist, "v2").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, opts); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dist, "update-ref", "-d", "refs/heads/main")
	if _, err := release.Push(work, opts); err == nil {
		t.Fatal("accepted deleted main")
	}
	refs, err := work.Raw("ls-remote", "--refs", "--", dist,
		"refs/heads/main", "refs/tags/v2")
	if err != nil || refs != "" {
		t.Fatalf("dist changed: %q, %v", refs, err)
	}
}

func TestPrepareUsesPinnedSourceAfterHeadChanges(t *testing.T) {
	work, dist := fixture(t)
	old, err := work.Git("rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	committed(t, work, "new.txt", "not checked\n")
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil).FromCommit(old)
	made, err := release.Prepare(work, opts)
	if err != nil {
		t.Fatal(err)
	}
	_, err = work.Git("cat-file", "-e", made.Commit()+":new.txt")
	if err == nil {
		t.Fatal("prepared the newer unpinned HEAD")
	}
}

func TestBelowUsesPinnedNestedGame5(t *testing.T) {
	work := belowRepo(t, map[string]string{
		"sub/.game":                      "omit old-legacy\n",
		"sub/.game5/omissions/docs.game": "old-docs\n",
	})
	old, err := work.Git("rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	committed(t, work, "sub/.game", "omit new-legacy\n")
	committed(t, work, "sub/.game5/omissions/docs.game", "new-docs\n")
	lines, err := release.Below(work, plain().FromCommit(old))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, line := range lines {
		names = append(names, line.String())
	}
	joined := strings.Join(names, "\n")
	if !strings.Contains(joined, "old-legacy") ||
		!strings.Contains(joined, "old-docs") ||
		strings.Contains(joined, "new-legacy") ||
		strings.Contains(joined, "new-docs") {
		t.Fatalf("read wrong revision: %s", joined)
	}
}

// A failed parent read is not evidence that a release is a root commit.
type failReleaseParent struct{ base repo.Runner }

func (r failReleaseParent) Run(
	dir, stdin string, env, args []string,
) (string, error) {
	if len(args) > 0 && args[0] == "rev-list" {
		return "", errors.New("parent lookup refused")
	}
	return r.base.Run(dir, stdin, env, args)
}

func TestReleaseRefusesFailedParentRead(t *testing.T) {
	work, dist := fixture(t)
	opts := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, opts); err != nil {
		t.Fatal(err)
	}
	raced := repo.At(work.Dir(), failReleaseParent{base: repo.Exec()})
	if _, err := release.Push(raced, opts); err == nil ||
		!strings.Contains(err.Error(), "parent lookup refused") {
		t.Fatalf("parent lookup failure not reported: %v", err)
	}
	refs, err := work.Raw("ls-remote", "--refs", "--", dist)
	if err != nil || refs != "" {
		t.Fatalf("dist changed: %q, %v", refs, err)
	}
}

func TestStackReadsPatchesFromPinnedSource(t *testing.T) {
	own, dist, members := stackFixture(t)
	patch := diffOf(t, memberDir(own, "a"), "a.go", "package a // pinned\n")
	addFiles(t, own.Dir(), map[string]string{"patches/a/one.patch": patch})
	pinned, err := own.Git("rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	addFiles(t, own.Dir(), map[string]string{
		"patches/a/one.patch": "not a patch\n",
	})
	opts := stackOptions(dist).FromCommit(pinned)
	made, err := release.Stack(own, opts, members)
	if err != nil {
		t.Fatal(err)
	}
	body, err := own.Show(made.Commit(), "a/a.go")
	if err != nil || !strings.Contains(body, "pinned") {
		t.Fatalf("pinned patch missing: %q %v", body, err)
	}
}

// pauseMemberFetch pauses one stack after fetching member a. A second
// stack can fetch a different a while the first is stopped.
type pauseMemberFetch struct {
	base    repo.Runner
	fetched chan struct{}
	resume  chan struct{}
}

func (r pauseMemberFetch) Run(
	dir, stdin string, env, args []string,
) (string, error) {
	out, err := r.base.Run(dir, stdin, env, args)
	if err == nil && len(args) > 0 && args[0] == "fetch" &&
		strings.HasSuffix(args[len(args)-1], "/a") {
		close(r.fetched)
		<-r.resume
	}
	return out, err
}

func TestConcurrentStacksKeepMemberRefsSeparate(t *testing.T) {
	own, dist, _ := stackFixture(t)
	member := memberDir(own, "a")
	gitIn(t, member, "checkout", "-q", "-b", "other")
	addFiles(t, member, map[string]string{"a.go": "package a // other\n"})
	gitIn(t, member, "checkout", "-q", "main")
	first := []release.Member{release.Taken("a", "main", member, false)}
	second := []release.Member{release.Taken("a", "other", member, false)}
	options := func(tag string) release.Options {
		return release.For("stack", dist, tag).
			Swept(sworn, nil, nil).By("Ada Lovelace")
	}
	runner := pauseMemberFetch{base: repo.Exec(),
		fetched: make(chan struct{}), resume: make(chan struct{})}
	type answer struct {
		made *release.Stacked
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		made, err := release.Stack(repo.At(own.Dir(), runner), options("vA"), first)
		done <- answer{made, err}
	}()
	select {
	case <-runner.fetched:
	case <-time.After(15 * time.Second):
		t.Fatal("first fetch did not finish")
	}
	later, err := release.Stack(own, options("vB"), second)
	close(runner.resume)
	if err != nil {
		t.Fatal(err)
	}
	earlier := <-done
	if earlier.err != nil {
		t.Fatal(earlier.err)
	}
	a, err := own.Show(earlier.made.Commit(), "a/a.go")
	if err != nil || strings.Contains(a, "other") {
		t.Fatalf("first used second member: %q, %v", a, err)
	}
	b, err := own.Show(later.Commit(), "a/a.go")
	if err != nil || !strings.Contains(b, "other") {
		t.Fatalf("second member missing: %q, %v", b, err)
	}
	refs, err := own.Git("for-each-ref", "--format=%(refname)",
		"refs/game/stack/")
	if err != nil || refs != "" {
		t.Fatalf("temporary refs left: %q, %v", refs, err)
	}
}

func TestStackCleansTemporaryRefForAnnotatedMemberTag(t *testing.T) {
	own, dist, _ := stackFixture(t)
	member := memberDir(own, "a")
	gitIn(t, member, "tag", "-a", "v1", "-m", "one")
	members := []release.Member{release.Taken("a", "v1", member, false)}
	if _, err := release.Stack(own, stackOptions(dist), members); err != nil {
		t.Fatal(err)
	}
	refs, err := own.Git("for-each-ref", "--format=%(refname)",
		"refs/game/stack/")
	if err != nil || refs != "" {
		t.Fatalf("temporary refs remain: %q, %v", refs, err)
	}
}

type failFetchedRefRead struct{ base repo.Runner }

func (r failFetchedRefRead) Run(
	dir, stdin string, env, args []string,
) (string, error) {
	if len(args) >= 3 && args[0] == "rev-parse" &&
		strings.HasPrefix(args[2], "refs/game/stack/") {
		return "", errors.New("ref lookup failed")
	}
	return r.base.Run(dir, stdin, env, args)
}

func TestStackNamesTemporaryRefWhenFetchLookupFails(t *testing.T) {
	own, dist, members := stackFixture(t)
	raced := repo.At(own.Dir(), failFetchedRefRead{base: repo.Exec()})
	if _, err := release.Stack(raced, stackOptions(dist), members); err == nil ||
		!strings.Contains(err.Error(), "temporary ref refs/game/stack/") ||
		!strings.Contains(err.Error(), "may remain") {
		t.Fatalf("missing cleanup warning: %v", err)
	}
	if _, err := own.Git("rev-parse", "--verify",
		"refs/game/release/v1"); err == nil {
		t.Fatal("failed preparation left a release ref")
	}
}
