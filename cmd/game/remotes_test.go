package main

import (
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// githubDist is the GitHub url a test names as a dist. no test gives it
// to a process: git is a mock that answers for it, or sends to a bare
// repository on this machine in its place.
const githubDist = "https://github.com/owner/repo"

// ghURL is the url a mock GitHub gives for a pull request it opened.
const ghURL = "https://github.com/owner/repo/pull/7"

// localRun runs the real git on this machine with the words it is given.
type localRun struct{}

// run starts git. the mocks below hand it only calls that stay here.
func (localRun) run(dir, stdin string, env, args []string) (string, error) {
	return repo.Exec().Run(dir, stdin, env, args)
}

// translating is git that sends to a bare repository in place of a url:
// every word that is the url is the path, so the real git it starts is
// never given a remote that is not on this machine.
type translating struct{ url, bare string }

// run starts git with the url put back to the path, and refuses a call
// that would still name a remote.
func (via translating) run(dir, stdin string, env, args []string) (string,
	error) {
	// Git reports the logical destination even though this mock routes
	// transport to a local bare repository.
	if len(args) == 4 && args[0] == "ls-remote" &&
		args[1] == "--get-url" && args[2] == "--" && args[3] == via.url {
		return via.url + "\n", nil
	}
	local := make([]string, count.Nothing, len(args))
	for _, arg := range args {
		if arg == via.url {
			arg = via.bare
		}
		local = append(local, arg)
	}
	for _, arg := range local {
		if strings.Contains(arg, "://") || strings.Contains(arg, "@") {
			return "", &leaving{words: local}
		}
	}
	return repo.Exec().Run(dir, stdin, env, local)
}

// leaving is the error for a call that would have named a remote.
type leaving struct{ words []string }

// Error says which call it was.
func (call *leaving) Error() string {
	return "a test's git was given a remote: " + strings.Join(call.words, " ")
}

// translatedRunner is a mock of git that sends everything for url to the
// bare repository, with the real git, and anything else to this machine.
func translatedRunner(t *testing.T, url, bare string) repo.Runner {
	t.Helper()
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).DoAndReturn(translating{url: url, bare: bare}.run).
		AnyTimes()
	return mock
}

// isLsRemote matches the git call that reads a remote's main: the one
// contact a dry run has with dist.
type isLsRemote struct{ url string }

// Matches is whether the words are ls-remote of the url.
func (rule isLsRemote) Matches(words any) bool {
	args, ok := words.([]string)
	return ok && len(args) > count.One+1 && args[count.First] == "ls-remote" &&
		args[count.One] == "--" && args[count.One+1] == rule.url
}

// String names the rule for a failure.
func (rule isLsRemote) String() string { return "ls-remote of " + rule.url }

// readsLocally matches the git calls that only read this repository: none
// pushes, tags, fetches or writes a setting.
type readsLocally struct{}

// the first words of the calls that only read.
var readingWords = []string{"rev-parse", "rev-list", "log", "for-each-ref", "cat-file",
	"symbolic-ref", "show"}

// Matches is whether the words only read this repository.
func (readsLocally) Matches(words any) bool {
	args, ok := words.([]string)
	if !ok || count.None(len(args)) {
		return false
	}
	switch args[count.First] {
	case "ls-remote":
		return len(args) > count.One && args[count.One] == "--get-url"
	case "remote":
		return len(args) > count.One && args[count.One] == "get-url"
	case "config":
		return len(args) > count.One && (args[count.One] == "--get" ||
			args[count.One] == "--null")
	}
	for _, word := range readingWords {
		if args[count.First] == word {
			return true
		}
	}
	return false
}

// String names the rule for a failure.
func (readsLocally) String() string { return "a git call that only reads" }

// planningRunner is a mock of git for a dry run: it expects the one read
// of url's main, answers it with main, lets the reads of this repository
// through to the real git, and fails the test on any other call, a push or
// a tag among them.
func planningRunner(t *testing.T, url, main string) repo.Runner {
	t.Helper()
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		isLsRemote{url: url}).Return(main, nil).Times(count.One)
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any(),
		readsLocally{}).DoAndReturn(localRun{}.run).AnyTimes()
	return mock
}
