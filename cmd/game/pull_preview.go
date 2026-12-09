package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
)

// previewRoadMerge compares the checked-out branch with its selected road
// in a disposable repository. No fetch ref or object is written here.
func previewRoadMerge(here repo.Repo, cfg config.Config, out io.Writer) error {
	branch, base, err := previewBranch(here)
	if err != nil {
		return err
	}
	if plumbing.ReferenceName("refs/heads/"+branch).Validate() != nil {
		return fmt.Errorf("pull preview: invalid branch name")
	}
	road, err := roadFor(here, cfg, consoleOf(out))
	if err != nil {
		return err
	}
	if err := previewHistory(here); err != nil {
		return err
	}
	if !repo.Elsewhere(road) && !strings.HasPrefix(road, "file://") &&
		!filepath.IsAbs(road) {
		road = filepath.Join(here.Dir(), road)
	}
	scratch, err := readyScratch(here)
	if err != nil {
		return fmt.Errorf("pull preview: scratch repository: %w", err)
	}
	defer os.RemoveAll(scratch)
	if err := readyFetchBranch(scratch, road, branch); err != nil {
		return fmt.Errorf("pull preview: road could not be fetched; "+
			"readiness is unknown: %w", err)
	}
	shallow, err := readyGit(scratch, "rev-parse", "--is-shallow-repository")
	if err != nil || strings.TrimSpace(shallow) != "false" {
		return fmt.Errorf("pull preview: road has shallow history; " +
			"readiness is unknown")
	}
	if err := readyAttach(here, scratch); err != nil {
		return fmt.Errorf("pull preview: local objects: %w", err)
	}
	tip, err := readyGit(scratch, "rev-parse", "--verify",
		"refs/remotes/road/"+branch+"^{commit}")
	if err != nil {
		return fmt.Errorf("pull preview: road branch: %w", err)
	}
	tip = strings.TrimSpace(tip)
	nowBranch, nowBase, err := previewBranch(here)
	if err != nil {
		return err
	}
	if branch != nowBranch || base != nowBase {
		return fmt.Errorf("pull preview: the checked-out branch changed; try again")
	}
	return sayRoadPreview(here, scratch, branch, base, tip, out)
}

// previewBranch reads a clean branch without letting Git refresh its index.
func previewBranch(here repo.Repo) (string, string, error) {
	if os.Getenv("GIT_INDEX_FILE") != "" {
		return "", "", fmt.Errorf("pull preview: custom Git index; " +
			"readiness is unknown")
	}
	env := append(readyEnv(), "GIT_OPTIONAL_LOCKS=0")
	branch, err := here.GitEnv(env, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || branch == "" {
		return "", "", fmt.Errorf("pull preview: check out a branch first")
	}
	status, err := here.GitEnv(env, "status", "--porcelain")
	if err != nil {
		return "", "", err
	}
	if status != "" {
		return "", "", fmt.Errorf("pull preview: the working tree has " +
			"changes; commit or stash them first")
	}
	base, err := here.GitEnv(env, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", "", fmt.Errorf("pull preview: current commit: %w", err)
	}
	return branch, base, nil
}

// previewHistory refuses incomplete or rewritten local commit history.
func previewHistory(here repo.Repo) error {
	shallow, err := here.GitEnv(readyEnv(), "rev-parse",
		"--is-shallow-repository")
	if err != nil || shallow != "false" {
		return fmt.Errorf("pull preview: shallow or unreadable history; " +
			"readiness is unknown")
	}
	cfg, err := here.GitEnv(readyEnv(), "config", "--null", "--list")
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(cfg, "\x00") {
		key, _, _ := strings.Cut(entry, "\n")
		key = strings.ToLower(key)
		if key == "extensions.partialclone" ||
			strings.HasPrefix(key, "remote.") && strings.HasSuffix(key, ".promisor") {
			return fmt.Errorf("pull preview: partial clone; readiness is unknown")
		}
	}
	if reason := readyHistoryUncertain(here); reason != "" {
		return fmt.Errorf("pull preview: %s", reason)
	}
	return nil
}

// sayRoadPreview reports both pinned tips and whether their merge is known.
func sayRoadPreview(here repo.Repo, scratch, branch, base, tip string,
	out io.Writer) error {
	counts, err := readyGit(scratch, "rev-list", "--left-right", "--count",
		base+"..."+tip)
	if err != nil {
		return fmt.Errorf("pull preview: incomplete branch history; "+
			"readiness is unknown: %w", err)
	}
	fields := strings.Fields(counts)
	if len(fields) != 2 {
		return fmt.Errorf("pull preview: cannot count commits")
	}
	ahead, err := strconv.Atoi(fields[0])
	if err != nil {
		return fmt.Errorf("pull preview: invalid local count: %w", err)
	}
	behind, err := strconv.Atoi(fields[1])
	if err != nil {
		return fmt.Errorf("pull preview: invalid road count: %w", err)
	}
	fmt.Fprintf(out, "pull preview: local %s %s\n", branch, base)
	fmt.Fprintf(out, "pull preview: road %s %s\n", branch, tip)
	fmt.Fprintf(out, "pull preview: local ahead %d; road ahead %d\n",
		ahead, behind)
	if behind == 0 {
		fmt.Fprintln(out, "pull preview: local branch already contains the road")
		return nil
	}
	if ahead == 0 {
		fmt.Fprintln(out, "pull preview: fast-forward available")
	} else {
		result := previewMergeResult(here, scratch, base, tip)
		fmt.Fprintln(out, "pull preview:", result)
	}
	fmt.Fprintln(out, "pull preview: a clean tree merge can still be blocked "+
		"by ignored files or hooks")
	fmt.Fprintf(out, "pull preview: to merge these exact tips: "+
		"game pull merge --expect %s --expect-head %s\n", tip, base)
	fmt.Fprintln(out, "pull preview: add --sign to sign a new merge commit")
	return nil
}

// previewMergeResult refuses to predict custom or incomplete merge rules.
func previewMergeResult(here repo.Repo, scratch, base, tip string) string {
	cfg, err := here.GitEnv(readyEnv(), "config", "--null", "--list")
	if err != nil {
		return "unknown: cannot inspect merge configuration"
	}
	if reason := readyUncertain(here, cfg); reason != "" {
		return reason
	}
	return readyMerge(here, scratch, base, tip)
}
