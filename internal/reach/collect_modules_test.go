package reach_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/reach"
)

// the nested module of a collection: its path, and its directory under
// the repository.
const (
	nestedModule = "example.com/azazel"
	nestedRel    = "azazel"
)

// nestedCollected is a repository whose package is in a module nested
// under it, and its plan: the key names the files from the repository
// root, as keys of a nested module are made.
func nestedCollected(t *testing.T) reach.Plan {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"azazel/a/a.go": collectedCode, "azazel/a/a_test.go": collectedTests,
	} {
		at := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	key := keyOf("azazel/a/a.go", "azazel/a/a_test.go")
	key.Package = nestedModule + "/a"
	return reach.Plan{Root: root, Dir: dir, Module: nestedModule,
		Rel: nestedRel, Key: key, Workers: 1, Timeout: time.Minute,
		Clock: ticking()}
}

// a package of a nested module is built in its module's directory, so
// -coverpkg=./... is that module's packages, and run in its own folder
// there. what it reached is named from the repository root, as its key
// names its files. the mock expects every call in the module.
func TestCollectPlansAPackageInItsModule(t *testing.T) {
	t.Parallel()
	plan := nestedCollected(t)
	module := filepath.Join(plan.Dir, nestedRel)
	pkgDir := filepath.Join(module, "a")
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(module, "go", having("-coverpkg=./...")).
		Return("", nil)
	mock.EXPECT().Run(pkgDir, gomock.Any(), having("-test.list")).
		Return("TestF\n", nil)
	mock.EXPECT().Run(pkgDir, "env", having("-test.run")).
		DoAndReturn(profiles{write: map[string]string{
			"TestF": coverProfile(
				"example.com/azazel/a/a.go:3.14,5.2 1 1",
				"example.com/azazel/a/a.go:7.14,9.2 1 0")}}.run)
	mock.EXPECT().Run(module, "go", having("GOROOT")).
		Return(goroot+"\n", nil)
	mock.EXPECT().Run(module, "go", having("-json")).Return("", nil)
	cov, _, err := reach.Collect(mock, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(cov.Tests) != 1 || !slices.Equal(cov.Tests[0].Reached,
		[]string{"azazel/a/a.go:F"}) || cov.Tests[0].Everything {
		t.Errorf("tests %+v", cov.Tests)
	}
}

// the anti-test: a plan whose Rel is "." is the module at the top, run
// at the repository and its files named as its profile names them, with
// nothing put before them.
func TestAntiAPlanAtTheTopIsTheRepository(t *testing.T) {
	t.Parallel()
	plan := collected(t)
	plan.Rel = "."
	mock := expect(t, plan, "TestF\n", profiles{write: map[string]string{
		"TestF": coverProfile(blockF+"1", blockG+"0")}})
	cov, _, err := reach.Collect(mock, plan)
	if err != nil || len(cov.Tests) != 1 || !slices.Equal(
		cov.Tests[0].Reached, []string{"a/a.go:F"}) {
		t.Errorf("%v, tests %+v", err, cov.Tests)
	}
}
