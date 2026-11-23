package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/janearc/game/internal/release"
	"github.com/janearc/game/internal/repo"
)

// prBase is the branch a release pull request asks to merge into.
const prBase = "main"

// githubPrefixes are the starts of the dist urls that name a GitHub
// repository, each followed by `OWNER/REPO` and an optional .git.
var githubPrefixes = []string{
	"git@github.com:",
	"https://github.com/",
	"ssh://git@github.com/",
}

// prBranch is the branch on dist a release at tag goes to.
func prBranch(tag string) string { return "release/" + tag }

// prBody is what a release pull request says of itself. it is one line,
// so a person running the command by hand can paste it.
func prBody(name, tag string) string {
	return fmt.Sprintf("This is game's release %s %s. Merge it with "+
		"a merge commit, not squash or rebase, so the tagged commit "+
		"stays in main's history.", name, tag)
}

// githubRepo reads `OWNER/REPO` from a dist url that names a GitHub
// repository, and refuses any other.
func githubRepo(dist string) (string, error) {
	for _, prefix := range githubPrefixes {
		rest, found := strings.CutPrefix(dist, prefix)
		if !found {
			continue
		}
		rest = strings.TrimSuffix(rest, ".git")
		owner, name, split := strings.Cut(rest, "/")
		if split && slugPart(owner) && slugPart(name) {
			return owner + "/" + name, nil
		}
	}
	return "", errors.New("it is not git@github.com:OWNER/REPO, " +
		"https://github.com/OWNER/REPO or " +
		"ssh://git@github.com/OWNER/REPO")
}

// slugPart is whether text is a name GitHub gives an owner or a
// repository: some letters, digits, dots, dashes and underscores.
func slugPart(text string) bool {
	return text != "" && !strings.ContainsFunc(text, notSlug)
}

// notSlug is whether a character cannot be in an owner or repository.
func notSlug(char rune) bool {
	letter := char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
	digit := char >= '0' && char <= '9'
	return !letter && !digit && char != '.' && char != '-' && char != '_'
}

// pullRequested says what a push to a branch did and opens the pull
// request for it, through hub. a push that main already holds sends and
// opens nothing.
func pullRequested(hub github, res *release.Result, pr pullRequest,
	tag, dist string, out io.Writer) error {
	commit := repo.Short(res.Commit())
	if res.Skipped() {
		fmt.Fprintf(out, "dist (clean): %s: main already at %s; "+
			"nothing pushed and no pull request opened\n", dist,
			commit)
		return nil
	}
	fmt.Fprintf(out, "dist (clean): %s: %s at %s, tagged %s\n", dist,
		pr.head, commit, tag)
	url, err := hub.OpenPullRequest(pr)
	if err != nil {
		return fmt.Errorf("branch %s and tag %s are already on dist, "+
			"but gh could not open the pull request (%v); run it "+
			"by hand: %s", pr.head, tag, err, pr.byHand())
	}
	fmt.Fprintf(out, "pull request: %s\n", url)
	return nil
}
