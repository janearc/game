package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// pullRequest is what game asks GitHub to open for a release: the
// repository, the branch it merges into and the one it comes from, and
// what it is called and says.
type pullRequest struct {
	slug  string
	base  string
	head  string
	title string
	body  string
}

// pullRequestOf is the pull request for the release of the project name at
// tag, on the GitHub repository slug. the dry run prints it, and the real
// push asks for it, from this one function.
func pullRequestOf(slug, name, tag string) pullRequest {
	return pullRequest{slug: slug, base: prBase, head: prBranch(tag),
		title: name + " " + tag, body: prBody(name, tag)}
}

// args are the arguments gh is given to open the pull request.
func (pr pullRequest) args() []string {
	return []string{"pr", "create", "--repo", pr.slug, "--base", pr.base,
		"--head", pr.head, "--title", pr.title, "--body", pr.body}
}

// byHand is the gh command a person can run when game could not.
func (pr pullRequest) byHand() string {
	words := append([]string{"gh"}, pr.args()...)
	for i, word := range words {
		words[i] = shellWord(word)
	}
	return strings.Join(words, " ")
}

// shellWord keeps each argument literal when the recovery command is pasted
// into a shell, including quotes and command substitutions in a name.
func shellWord(word string) string {
	if word != "" && !strings.ContainsFunc(word, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			r >= '0' && r <= '9' || strings.ContainsRune("_./:-", r))
	}) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", "'\\''") + "'"
}

// github is what game asks of GitHub, and the only place game runs gh.
// a test hands in a mock, so no test reaches the network.
type github interface {
	// OpenPullRequest opens the pull request and gives its url.
	OpenPullRequest(pr pullRequest) (string, error)
}

// ghRunner runs the gh command. ghExec is the real one and the only code
// that starts gh; a test hands in a mock.
type ghRunner interface {
	// Run runs gh in dir with args, and gives what it printed on standard
	// output and on standard error, and why it failed if it did.
	Run(dir string, args []string) (out, errs string, err error)
}

// ghExec is the gh command on the path.
type ghExec struct{}

// Run starts gh.
func (ghExec) Run(dir string, args []string) (string, string, error) {
	cmd := exec.Command("gh", args...)
	cmd.Dir = dir
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	return out.String(), errs.String(), err
}

// ghCLI is GitHub through the gh command, run in dir.
type ghCLI struct {
	dir string
	run ghRunner
}

// OpenPullRequest runs gh and gives the url it prints. a failure carries
// what gh said on standard error.
func (cli ghCLI) OpenPullRequest(pr pullRequest) (string, error) {
	out, errs, err := cli.run.Run(cli.dir, pr.args())
	if err != nil {
		said := strings.TrimSpace(errs)
		if said != "" {
			return "", fmt.Errorf("%w: %s", err, said)
		}
		return "", err
	}
	return strings.TrimSpace(out), nil
}
