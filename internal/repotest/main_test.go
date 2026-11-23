package repotest_test

import (
	"os"
	"testing"

	"github.com/janearc/game/internal/repotest"
)

// TestMain keeps the git these tests start on this machine and from
// starting maintenance of its own.
func TestMain(suite *testing.M) {
	if err := repotest.QuietGit(); err != nil {
		panic(err)
	}
	os.Exit(suite.Run())
}
