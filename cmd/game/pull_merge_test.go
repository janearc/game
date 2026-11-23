package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
	"go.uber.org/mock/gomock"
)

func TestPullFlagsNeedExplicitMergeAndCompleteIDs(t *testing.T) {
	for _, args := range [][]string{
		{"--sign"}, {"--expect", strings.Repeat("a", 40)},
		{"--expect-head", strings.Repeat("b", 40)},
		{"merge", "--expect", "abc"},
		{"merge", "--expect-head", strings.Repeat("g", 40)},
		{"merge", "--expect", ""}, {"unexpected"},
		{"--preview", "merge"}, {"--preview", "--sign"},
		{"--preview", "--expect", strings.Repeat("a", 40)},
		{"preview", "merge"}, {"preview", "--sign"},
		{"preview", "--expect", strings.Repeat("a", 40)},
		{"preview", "--expect-head", strings.Repeat("a", 40)},
	} {
		call, err := parsedCall("pull", args)
		if err != nil {
			t.Fatalf("parse %q: %v", args, err)
		}
		if err := pullVerb(repoAt(t.TempDir()), config.Config{}, call); err == nil {
			t.Errorf("pull accepted %q", args)
		}
	}
}

// The actual command prints usable pins, then merges those exact commits.
func TestPullPreviewAndMergeThroughGameCLI(t *testing.T) {
	local, remote, road := divergentRoad(t, false)
	commitFile(t, repoAt(local), ".game", "name x\n", "project")
	signingFixture(t, local)
	head := gitAt(t, local, "rev-parse", "HEAD")
	tip := gitAt(t, remote, "rev-parse", "HEAD")
	marker := filepath.Join(t.TempDir(), "pull-hook-ran")
	lines := []string{"var HOOKFILE " + marker}
	lines = append(lines, block("x", road, "")...)
	lines = append(lines, `hook pull :: touch "$HOOKFILE"`)
	home := homeHolding(t, lines...)
	var out, errs bytes.Buffer
	command := "game pull merge --expect " + tip + " --expect-head " + head
	for _, word := range []string{"preview", "--preview"} {
		out.Reset()
		errs.Reset()
		child := gameIn(t, local, home, &out, &errs, "pull", word)
		if code := endedWith(t, child.Run()); code != exitOK {
			t.Fatalf("%s exit %d: %s\n%s", word, code, &out, &errs)
		}
		if !strings.Contains(out.String(), command) || !strings.Contains(out.String(), "clean") {
			t.Fatalf("%s did not give pinned clean merge:\n%s", word, &out)
		}
		if got := gitAt(t, local, "rev-parse", "HEAD"); got != head {
			t.Fatalf("%s moved HEAD: %s", word, got)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("%s ran the pull hook: %v", word, err)
		}
	}
	out.Reset()
	errs.Reset()
	child := gameIn(t, local, home, &out, &errs, "pull", "merge",
		"--expect", tip, "--expect-head", head, "--sign")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("merge exit %d: %s\n%s", code, &out, &errs)
	}
	parents := strings.Fields(gitAt(t, local, "rev-list", "--parents", "-n", "1", "HEAD"))
	if len(parents) != 3 || parents[1] != head || parents[2] != tip {
		t.Fatalf("merge parents: %v", parents)
	}
	if state := gitAt(t, local, "log", "-1", "--format=%G?"); state != "G" {
		t.Fatalf("CLI merge signature state %q", state)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("merge did not run the pull hook: %v", err)
	}
}

// The ordinary CLI pull still fast-forwards without a preview or merge mode.
func TestPullThroughGameCLIRemainsFastForwardOnly(t *testing.T) {
	one, two, road, _ := stickyFixture(t)
	commitFile(t, one, ".game", "name x\n", "project")
	gitAt(t, one.Dir(), "push", road, "work")
	gitAt(t, two.Dir(), "fetch", road, "work")
	gitAt(t, two.Dir(), "merge", "--ff-only", "FETCH_HEAD")
	commitFile(t, two, "ahead.txt", "road\n", "road")
	gitAt(t, two.Dir(), "push", road, "work")
	tip := gitAt(t, two.Dir(), "rev-parse", "HEAD")
	home := homeHolding(t, block("x", road, "")...)
	var out, errs bytes.Buffer
	child := gameIn(t, one.Dir(), home, &out, &errs, "pull")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("pull exit %d: %s\n%s", code, &out, &errs)
	}
	if head := gitAt(t, one.Dir(), "rev-parse", "HEAD"); head != tip {
		t.Fatalf("pulled %s; want %s", head, tip)
	}
}

// The road can advance immediately after fetch. The operator's approved
// commit remains the parent, not a fresh read of that moving branch.
func TestPullMergeUsesFetchedCommitWhenRoadAdvances(t *testing.T) {
	local, remote, road := divergentRoad(t, false)
	one, two := repoAt(local), repoAt(remote)
	head := gitAt(t, local, "rev-parse", "HEAD")
	tip := gitAt(t, remote, "rev-parse", "HEAD")
	git := NewMockRunner(gomock.NewController(t))
	git.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(dir, stdin string, env, args []string) (string, error) {
			out, err := one.Runner().Run(dir, stdin, env, args)
			if err == nil && len(args) > 0 && args[0] == "fetch" {
				commitFile(t, two, "after-fetch.txt", "new road", "new road")
				gitAt(t, remote, "push", road, "work")
			}
			return out, err
		}).AnyTimes()
	changed := repo.At(local, git)
	err := pullRoadAsked(changed, cfgFor(t, "", road, ""), &bytes.Buffer{},
		pullAsk{merge: true, expectHead: head, expect: tip})
	if err != nil {
		t.Fatal(err)
	}
	parents := strings.Fields(gitAt(t, local, "rev-list", "--parents", "-n", "1", "HEAD"))
	if len(parents) != 3 || parents[1] != head || parents[2] != tip {
		t.Fatalf("merged moving road instead of fetched tip: %v", parents)
	}
	if _, err := os.Stat(filepath.Join(local, "after-fetch.txt")); !os.IsNotExist(err) {
		t.Fatalf("new road content appeared: %v", err)
	}
}

// divergentRoad has independent commits on the current branch and road.
func divergentRoad(t *testing.T, conflict bool) (local, remote, road string) {
	t.Helper()
	one, two, road, _ := stickyFixture(t)
	gitAt(t, two.Dir(), "push", road, "work")
	if conflict {
		commitFile(t, one, "a.txt", "local\n", "local")
		commitFile(t, two, "a.txt", "road\n", "road")
	} else {
		commitFile(t, one, "local.txt", "local\n", "local")
		commitFile(t, two, "road.txt", "road\n", "road")
	}
	gitAt(t, two.Dir(), "push", road, "work")
	return one.Dir(), two.Dir(), road
}

func TestPullMergePreservesBothDivergedHistories(t *testing.T) {
	local, remote, road := divergentRoad(t, false)
	one, two := repoAt(local), repoAt(remote)
	head := gitAt(t, local, "rev-parse", "HEAD")
	tip := gitAt(t, remote, "rev-parse", "HEAD")
	var out bytes.Buffer
	err := pullRoadAsked(one, cfgFor(t, "", road, ""), &out,
		pullAsk{merge: true, expectHead: head, expect: tip})
	if err != nil {
		t.Fatalf("merge: %v\n%s", err, out.String())
	}
	parents := strings.Fields(gitAt(t, local, "rev-list", "--parents", "-n", "1", "HEAD"))
	if len(parents) != 3 || parents[1] != head || parents[2] != tip {
		t.Fatalf("merge parents %v, want local %s and road %s", parents, head, tip)
	}
	if got := gitAt(t, two.Dir(), "rev-parse", "HEAD"); got != tip {
		t.Fatalf("road source changed: %s", got)
	}
	if refs := gitAt(t, local, "for-each-ref", "--format=%(refname)", "refs/game/pull"); refs != "" {
		t.Fatalf("temporary refs left: %s", refs)
	}
	if !strings.Contains(out.String(), head) || !strings.Contains(out.String(), tip) {
		t.Fatalf("output does not name pinned commits: %s", out.String())
	}
}

func TestPullMergeRefusesRoadOrHeadMovedAfterPreview(t *testing.T) {
	for _, moved := range []string{"head", "road"} {
		t.Run(moved, func(t *testing.T) {
			local, remote, road := divergentRoad(t, false)
			head := gitAt(t, local, "rev-parse", "HEAD")
			tip := gitAt(t, remote, "rev-parse", "HEAD")
			if moved == "head" {
				commitFile(t, repoAt(local), "later.txt", "later", "later local")
			} else {
				commitFile(t, repoAt(remote), "later.txt", "later", "later road")
				gitAt(t, remote, "push", road, "work")
			}
			before := gitAt(t, local, "rev-parse", "HEAD")
			err := pullRoadAsked(repoAt(local), cfgFor(t, "", road, ""), &bytes.Buffer{},
				pullAsk{merge: true, expectHead: head, expect: tip})
			if err == nil || !strings.Contains(err.Error(), "moved since preview") {
				t.Fatalf("%s moved: %v", moved, err)
			}
			if after := gitAt(t, local, "rev-parse", "HEAD"); after != before {
				t.Fatalf("checkout moved: %s to %s", before, after)
			}
		})
	}
}

// signingFixture configures a disposable private key and verifier in the
// fixture only; it does not contact the operator's SSH agent.
func signingFixture(t *testing.T, local string) {
	t.Helper()
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen unavailable")
	}
	t.Setenv("SSH_AUTH_SOCK", "")
	t.Setenv("GIT_EDITOR", "true")
	key := filepath.Join(t.TempDir(), "key")
	cmd := exec.Command(keygen, "-q", "-t", "ed25519", "-N", "", "-f", key)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("test key: %v: %s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(t.TempDir(), "allowed")
	principal := gitAt(t, local, "config", "user.email")
	if err := os.WriteFile(allowed, append([]byte(principal+" "), pub...), 0o600); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"gpg.format": "ssh", "gpg.ssh.program": keygen,
		"gpg.ssh.allowedSignersFile": allowed, "user.signingkey": key,
	} {
		gitAt(t, local, "config", "--local", key, value)
	}
}

func TestPullMergeCanSignTheMergeCommit(t *testing.T) {
	local, remote, road := divergentRoad(t, false)
	signingFixture(t, local)
	head := gitAt(t, local, "rev-parse", "HEAD")
	tip := gitAt(t, remote, "rev-parse", "HEAD")
	err := pullRoadAsked(repoAt(local), cfgFor(t, "", road, ""), &bytes.Buffer{},
		pullAsk{merge: true, sign: true, expectHead: head, expect: tip})
	if err != nil {
		t.Fatal(err)
	}
	if state := gitAt(t, local, "log", "-1", "--format=%G?"); state != "G" {
		t.Fatalf("merge signature state %q, want G", state)
	}
}

func TestSignedPullConflictLeavesMergeForSignedContinuation(t *testing.T) {
	local, _, road := divergentRoad(t, true)
	commitFile(t, repoAt(local), ".game", "name x\n", "project")
	signingFixture(t, local)
	head := gitAt(t, local, "rev-parse", "HEAD")
	var out bytes.Buffer
	err := pullRoadAsked(repoAt(local), cfgFor(t, "", road, ""), &out,
		pullAsk{merge: true, sign: true})
	if err == nil || !strings.Contains(out.String(), "game merge --continue --sign") {
		t.Fatalf("conflict: %v\n%s", err, out.String())
	}
	if got := gitAt(t, local, "rev-parse", "HEAD"); got != head {
		t.Fatalf("conflicted HEAD changed: %s", got)
	}
	if paths := gitAt(t, local, "diff", "--name-only", "--diff-filter=U"); paths != "a.txt" {
		t.Fatalf("unmerged paths %q", paths)
	}
	if err := os.WriteFile(filepath.Join(local, "a.txt"), []byte("resolved\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitAt(t, local, "add", "a.txt")
	marker := filepath.Join(t.TempDir(), "merge-hook-ran")
	home := homeHolding(t, "var HOOKFILE "+marker,
		`hook merge :: touch "$HOOKFILE"`)
	var continued, errs bytes.Buffer
	child := gameIn(t, local, home, &continued, &errs,
		"merge", "--continue", "--sign")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("continue signed exit %d: %s\n%s", code, &continued, &errs)
	}
	if state := gitAt(t, local, "log", "-1", "--format=%G?"); state != "G" {
		t.Fatalf("continued merge signature state %q", state)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("continued merge did not run hook: %v", err)
	}
}

func TestMergeAbortRestoresThePremergeTree(t *testing.T) {
	local, _, road := divergentRoad(t, true)
	commitFile(t, repoAt(local), ".game", "name x\n", "project")
	head := gitAt(t, local, "rev-parse", "HEAD")
	if err := pullRoadAsked(repoAt(local), cfgFor(t, "", road, ""), &bytes.Buffer{},
		pullAsk{merge: true}); err == nil {
		t.Fatal("conflicting merge passed")
	}
	marker := filepath.Join(t.TempDir(), "merge-hook-ran")
	home := homeHolding(t, "var HOOKFILE "+marker,
		`hook merge :: touch "$HOOKFILE"`)
	var out, errs bytes.Buffer
	child := gameIn(t, local, home, &out, &errs, "merge", "--abort")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("abort exit %d: %s\n%s", code, &out, &errs)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("abort ran the merge hook: %v", err)
	}
	if got := gitAt(t, local, "rev-parse", "HEAD"); got != head {
		t.Fatalf("HEAD %s, want %s", got, head)
	}
	if status := gitAt(t, local, "status", "--porcelain"); status != "" {
		t.Fatalf("merge left changes: %s", status)
	}
}

func TestMergeFinishRefusesInvalidFlagsAndNoMerge(t *testing.T) {
	local, _, _ := divergentRoad(t, false)
	for _, args := range [][]string{
		{"--continue", "--abort"}, {"--continue", "branch"},
		{"--abort", "--sign"}, {"--abort", "branch"},
		{"--continue"}, {"--abort"},
	} {
		call := mustCall(t, "merge", args)
		if err := mergeVerb(repoAt(local), config.Config{}, call); err == nil {
			t.Errorf("merge accepted %q", args)
		}
	}
}

func TestMergeSignsLocalBranchWhenRequested(t *testing.T) {
	local, remote, _ := divergentRoad(t, false)
	gitAt(t, local, "fetch", remote, "work:refs/heads/other")
	signingFixture(t, local)
	call := mustCall(t, "merge", []string{"--sign", "other"})
	if err := mergeVerb(repoAt(local), config.Config{}, call); err != nil {
		t.Fatal(err)
	}
	if state := gitAt(t, local, "log", "-1", "--format=%G?"); state != "G" {
		t.Fatalf("merge signature state %q", state)
	}
}
