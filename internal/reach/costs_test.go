package reach_test

import (
	"errors"
	"path/filepath"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/reach"
)

// plainRun is what go test -json prints of the collected package: a
// test with a subtest, a test that fails, output, and a line that is
// no event.
const plainRun = `{"Action":"start","Package":"example.com/m/a"}
{"Action":"run","Test":"TestF"}
{"Action":"output","Test":"TestF","Output":"x"}
{"Action":"pass","Test":"TestF/sub","Elapsed":9}
{"Action":"pass","Test":"TestF","Elapsed":0.25}
{"Action":"fail","Test":"TestG","Elapsed":12.5}
not an event
{"Action":"pass","Elapsed":40}
`

// the seconds of a test are what a plain run of the package says, not
// the seconds of its run alone, and a test the plain run does not say
// keeps the seconds of its own run.
func TestCollectTakesSecondsFromAPlainRun(t *testing.T) {
	t.Parallel()
	plan := collected(t)
	// one worker: the clock ticks at each reading, so two workers
	// reading it in turn would give a test two seconds, not one.
	plan.Workers = 1
	mock := expect(t, plan, "TestF\nTestG\nTestBoth\n",
		profiles{plain: plainRun})
	cov, _, err := reach.Collect(mock, plan)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"TestF": 0.25, "TestG": 12.5}
	for _, test := range cov.Tests {
		if at, said := want[test.Name]; said && test.Seconds != at {
			t.Errorf("%s took %v, want %v", test.Name, test.Seconds, at)
		}
		if _, said := want[test.Name]; !said && test.Seconds != 1 {
			t.Errorf("%s took %v, want its own run's 1", test.Name,
				test.Seconds)
		}
	}
}

// plainMock is a runner of one test whose plain run prints that and
// fails with that.
func plainMock(t *testing.T, plan reach.Plan, printed string,
	failed error) *MockRunner {
	t.Helper()
	mock := NewMockRunner(gomock.NewController(t))
	mock.EXPECT().Run(plan.Dir, "go", having("-coverpkg")).Return("", nil)
	pkgDir := filepath.Join(plan.Dir, "a")
	mock.EXPECT().Run(pkgDir, gomock.Any(), having("-test.list")).
		Return("TestF\n", nil)
	mock.EXPECT().Run(plan.Dir, "go", having("GOROOT")).Return("", nil)
	mock.EXPECT().Run(pkgDir, "env", having("-test.run")).Return("", nil)
	mock.EXPECT().Run(plan.Dir, "go", having("-json")).
		Return(printed, failed)
	return mock
}

// anti: a plain run that said nothing changes nothing, every test
// keeps what its own run took; one that failed but printed still gives
// its seconds.
func TestAntiAPlainRunThatSaysNothingChangesNothing(t *testing.T) {
	t.Parallel()
	failed := errors.New("exit status 1")
	for printed, want := range map[string]float64{"": 1, plainRun: 0.25} {
		plan := collected(t)
		cov, _, err := reach.Collect(plainMock(t, plan, printed, failed),
			plan)
		if err != nil {
			t.Fatal(err)
		}
		if cov.Tests[0].Seconds != want {
			t.Errorf("printed %q: took %v, want %v", printed,
				cov.Tests[0].Seconds, want)
		}
	}
}
