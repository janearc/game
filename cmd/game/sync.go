package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// pullAsk is the operator's explicit choice to merge rather than only
// fast-forward, optionally pinned to the two commits they previewed.
type pullAsk struct {
	merge, sign        bool
	expect, expectHead string
}

// pullPreview recognizes both ways to request the read-only preview.
func pullPreview(call pzm.Call) bool {
	args := call.Args()
	return call.On("preview") || len(args) == 1 && args[0] == "preview"
}

// pullVerb leaves ordinary pulls fast-forward only. A signed merge and
// preview pins are deliberate choices; they cannot silently change a pull.
func pullVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	args := call.Args()
	merge := len(args) == 1 && args[0] == "merge"
	preview := len(args) == 1 && args[0] == "preview"
	if len(args) != 0 && !merge && !preview {
		return errors.New("pull takes preview or merge, not a branch name")
	}
	if pullPreview(call) {
		if merge || call.On("sign") || call.Given("expect") ||
			call.Given("expect-head") {
			return errors.New("pull preview cannot be combined with merge options")
		}
		return previewRoadMerge(here, cfg, call.Out())
	}
	ask := pullAsk{merge: merge, sign: call.On("sign"),
		expect: call.Value("expect"), expectHead: call.Value("expect-head")}
	if !ask.merge && (ask.sign || call.Given("expect") || call.Given("expect-head")) {
		return errors.New("pull --sign, --expect and --expect-head need pull merge")
	}
	if call.Given("expect") && !fullCommit(ask.expect) {
		return errors.New("pull --expect needs a full commit ID")
	}
	if call.Given("expect-head") && !fullCommit(ask.expectHead) {
		return errors.New("pull --expect-head needs a full commit ID")
	}
	return pullRoadAsked(here, cfg, call.Out(), ask)
}

// fullCommit accepts only complete lowercase SHA-1 or SHA-256 object IDs.
func fullCommit(value string) bool {
	if len(value) != 40 && len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// checkedBranch refuses detached heads and trees with work to protect.
func checkedBranch(here repo.Repo) (string, error) {
	branch, err := here.Branch()
	if err != nil {
		return "", err
	}
	if branch == "HEAD" {
		return "", fmt.Errorf("check out a branch first; HEAD is detached")
	}
	clean, err := here.Clean()
	if err != nil {
		return "", err
	}
	if !clean {
		return "", fmt.Errorf("the working tree has changes; " +
			"commit or stash them first")
	}
	return branch, nil
}

// stillAt refuses if the branch, its tip or the tree changed meanwhile.
func stillAt(here repo.Repo, branch, commit string) error {
	now, err := checkedBranch(here)
	if err != nil {
		return err
	}
	tip, err := here.Git("rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	if now != branch || tip != commit {
		return fmt.Errorf("the checked-out branch changed while waiting; " +
			"try again")
	}
	return nil
}

// pullRoad takes this branch's tip from the chosen road, fast-forward only.
func pullRoad(here repo.Repo, cfg config.Config, out io.Writer) error {
	return pullRoadAsked(here, cfg, out, pullAsk{})
}

// pullRoadAsked fetches a pinned road tip and applies only the requested
// operation after checking the checkout has not moved during the fetch.
func pullRoadAsked(here repo.Repo, cfg config.Config, out io.Writer,
	ask pullAsk) error {
	branch, err := checkedBranch(here)
	if err != nil {
		return err
	}
	road, err := roadFor(here, cfg, consoleOf(out))
	if err != nil {
		return err
	}
	before, err := here.Git("rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	if ask.expectHead != "" && before != ask.expectHead {
		return fmt.Errorf("pull: local branch moved since preview: got %s; "+
			"expected %s; preview again", before, ask.expectHead)
	}
	err = withFetchedBranch(here, road, branch, func(tip string) error {
		if err := stillAt(here, branch, before); err != nil {
			return err
		}
		if ask.expect != "" && tip != ask.expect {
			return fmt.Errorf("road branch moved since preview: got %s; "+
				"expected %s; preview again", tip, ask.expect)
		}
		if ask.merge {
			return mergeRoadTip(here, road, branch, before, tip, ask.sign, out)
		}
		_, err := here.Git("merge", "--ff-only", "--no-overwrite-ignore", tip)
		return err
	})
	if err != nil {
		return fmt.Errorf("pull %s: %w", branch, err)
	}
	after, err := here.Git("rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	if before == after {
		fmt.Fprintf(out, "pull: %s already contains the road tip from %s\n",
			branch, road)
	} else {
		fmt.Fprintf(out, "pull: %s is at %s from %s\n", branch,
			repo.Short(after), road)
	}
	return nil
}

// mergeRoadTip merges exactly the fetched commit, never a moving tracking
// ref. A conflict is left in Git's normal merge state for the operator.
func mergeRoadTip(here repo.Repo, road, branch, before, tip string,
	sign bool, out io.Writer) error {
	fmt.Fprintf(out, "pull: merging %s at %s into %s at %s\n",
		road, tip, branch, before)
	args := []string{"merge", "--no-edit", "--no-overwrite-ignore"}
	if sign {
		args = append(args, "-S")
	}
	args = append(args, "-m", "Merge road branch '"+branch+"'", tip)
	said, err := here.Git(args...)
	if err == nil {
		return nil
	}
	sayMergeStopped(here, out, sign)
	if said != "" {
		return fmt.Errorf("merge road: %s: %w", said, err)
	}
	return fmt.Errorf("merge road: %w", err)
}

// sayMergeStopped offers next steps only when Git left a merge in progress.
func sayMergeStopped(here repo.Repo, out io.Writer, sign bool) {
	merging, _ := here.Git("rev-parse", "-q", "--verify", "MERGE_HEAD")
	if merging == "" {
		return
	}
	fmt.Fprintln(out, "merge stopped; resolve and stage conflicts, or use game merge --abort")
	if sign {
		fmt.Fprintln(out, "finish with a signed commit using game merge --continue --sign")
	} else {
		fmt.Fprintln(out, "then use game merge --continue")
	}
}

// withFetchedBranch holds a private fetch ref while use reads its commit.
func withFetchedBranch(
	here repo.Repo, road, branch string, use func(string) error,
) (err error) {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	ref := fmt.Sprintf("refs/game/pull/%x", token)
	defer func() {
		if _, closeErr := here.Git("update-ref", "-d", ref); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("removing %s: %w", ref, closeErr))
		}
	}()
	from := "refs/heads/" + branch
	if _, err = here.Git("fetch", "--no-tags", "--no-write-fetch-head",
		"--refmap=", "--", road, from+":"+ref); err != nil {
		return err
	}
	tip, err := here.Git("rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return err
	}
	return use(tip)
}

// mergeVerb merges a local branch, or continues or aborts a merge.
func mergeVerb(here repo.Repo, _ config.Config, call pzm.Call) error {
	args := call.Args()
	if call.On("continue") || call.On("abort") {
		if call.On("continue") && call.On("abort") {
			return errors.New("merge --continue and --abort cannot be combined")
		}
		if len(args) != 0 {
			return errors.New("merge --continue and --abort take no branch name")
		}
		if call.On("abort") && call.On("sign") {
			return errors.New("merge --abort cannot sign a commit")
		}
		return finishMerge(here, call.On("abort"), call.On("sign"), call.Out())
	}
	if len(args) != 1 {
		return fmt.Errorf("merge needs one local branch name")
	}
	return mergeBranchAsked(here, args[0], call.On("sign"), call.Out())
}

// mergeBranch lets git make a merge commit and leaves conflicts to resolve.
func mergeBranch(here repo.Repo, branch string, out io.Writer) error {
	return mergeBranchAsked(here, branch, false, out)
}

// mergeBranchAsked signs a new merge commit only when explicitly requested.
func mergeBranchAsked(here repo.Repo, branch string, sign bool, out io.Writer) error {
	if branch == "" || branch == "HEAD" || strings.HasPrefix(branch, "-") ||
		plumbing.ReferenceName("refs/heads/"+branch).Validate() != nil {
		return fmt.Errorf("%q is not a local branch name", branch)
	}
	current, err := checkedBranch(here)
	if err != nil {
		return err
	}
	before, err := here.Git("rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	ref := "refs/heads/" + branch
	tip, err := here.Git("rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return fmt.Errorf("local branch %q: %w", branch, err)
	}
	if err := stillAt(here, current, before); err != nil {
		return err
	}
	message := "Merge branch '" + branch + "'"
	args := []string{"merge", "--no-edit", "--no-overwrite-ignore"}
	if sign {
		args = append(args, "-S")
	}
	args = append(args, "-m", message, tip)
	said, err := here.Git(args...)
	if err != nil {
		sayMergeStopped(here, out, sign)
		if said != "" {
			return fmt.Errorf("merge %s into %s: %s: %w", branch, current, said, err)
		}
		return fmt.Errorf("merge %s into %s: %w", branch, current, err)
	}
	fmt.Fprintf(out, "merge: %s into %s\n", branch, current)
	return nil
}

// finishMerge operates only on Git's merge state. It keeps the prepared
// message and, on request, signs the commit made by continuing.
func finishMerge(here repo.Repo, abort, sign bool, out io.Writer) error {
	head, err := here.Git("rev-parse", "-q", "--verify", "MERGE_HEAD")
	if err != nil || head == "" {
		return errors.New("no merge is in progress")
	}
	args := []string{}
	if sign {
		args = append(args, "-c", "commit.gpgsign=true")
	}
	args = append(args, "merge")
	if abort {
		args = append(args, "--abort")
	} else {
		args = append(args, "--continue")
	}
	said, err := here.GitEnv([]string{"GIT_EDITOR=:"}, args...)
	if err != nil {
		if said != "" {
			return fmt.Errorf("merge: %s: %w", said, err)
		}
		return fmt.Errorf("merge: %w", err)
	}
	if abort {
		fmt.Fprintln(out, "merge: aborted")
	} else {
		fmt.Fprintln(out, "merge: continued")
	}
	return nil
}
