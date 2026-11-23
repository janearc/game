//go:build unix

package reach_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/reach"
)

// the folders a collection makes, the work folder and one for each
// test's coverage, are made rwxr-xr-x. the process mask is cleared for
// the test so that what is asked for is what is made; the test is not
// parallel, so no other test makes a folder while it is.
func TestCollectMakesItsFoldersReadableByOthers(t *testing.T) {
	was := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(was) })
	plan := collected(t)
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(plan.Dir, "go", having("-coverpkg")).Return("", nil)
	mock.EXPECT().Run(gomock.Any(), gomock.Any(), having("-test.list")).
		Return("TestF\n", nil)
	mock.EXPECT().Run(plan.Dir, "go", having("GOROOT")).Return(goroot, nil)
	mock.EXPECT().Run(plan.Dir, "go", having("-json")).Return("", nil)
	var modes []os.FileMode
	mock.EXPECT().Run(filepath.Join(plan.Dir, "a"), "env",
		having("-test.run")).DoAndReturn(
		func(_, _ string, words ...string) (string, error) {
			cover := valueOf(words, "GOCOVERDIR")
			for _, folder := range []string{cover, filepath.Dir(cover)} {
				info, err := os.Stat(folder)
				if err != nil {
					t.Error(err)
					continue
				}
				modes = append(modes, info.Mode().Perm())
			}
			return "", nil
		})
	if _, _, err := reach.Collect(mock, plan); err != nil {
		t.Fatal(err)
	}
	if len(modes) != 2 || modes[0] != 0o755 || modes[1] != 0o755 {
		t.Errorf("folder modes %v, want two of %v", modes,
			os.FileMode(0o755))
	}
}
