package release_test

import (
	"os"
	"testing"

	"github.com/janearc/game/internal/repotest"
)

// TestMain keeps the git these tests start from starting maintenance of
// its own, which can write into a repository after a test is done.
func TestMain(suite *testing.M) {
	if err := repotest.QuietGit(); err != nil {
		panic(err)
	}
	os.Exit(suite.Run())
}
