package main

import (
	"context"
	"errors"

	"go.uber.org/mock/gomock"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrainingReceiptsKeepOrderAndPrivateMode(t *testing.T) {
	root := t.TempDir()
	first := trainJob{ID: "one", Submitted: time.Unix(1, 0), State: "queued", Args: []string{"/bin/true"}}
	second := trainJob{ID: "two", Submitted: time.Unix(2, 0), State: "queued", Args: []string{"/bin/false"}}
	if err := putTraining(root, second); err != nil {
		t.Fatal(err)
	}
	if err := putTraining(root, first); err != nil {
		t.Fatal(err)
	}
	jobs, err := trainingJobs(root)
	if err != nil || len(jobs) != 2 || jobs[0].ID != "one" || jobs[1].ID != "two" {
		t.Fatalf("jobs: %+v, %v", jobs, err)
	}
	info, err := os.Stat(filepath.Join(root, "one.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("receipt mode: %v %v", info, err)
	}
}

func TestAbandonedLaunchStopsAndIsNotRetried(t *testing.T) {
	root := t.TempDir()
	job := trainJob{ID: "lost", State: "launching", Args: []string{"/bin/true"}, Submitted: time.Now()}
	if err := putTraining(root, job); err != nil {
		t.Fatal(err)
	}
	if err := serveTraining(root, builtIn); err == nil {
		t.Fatal("abandoned launch did not stop worker")
	}
	jobs, err := trainingJobs(root)
	if err != nil || len(jobs) != 1 || jobs[0].State != "interrupted" || !jobs[0].UnknownChild {
		t.Fatalf("jobs: %+v, %v", jobs, err)
	}
	if err := retryTraining(root, []string{"lost"}, os.Stdout); err == nil {
		t.Fatal("uncertain child was retried")
	}
}

// TestTrainingOutcomesKeepTheFailureAndTheNextJob exercises real child
// processes without consuming the machine's GPU admission lane.
func TestTrainingOutcomesKeepTheFailureAndTheNextJob(t *testing.T) {
	root := t.TempDir()
	for _, example := range []struct{ id, command, want string }{
		{"failed", "/usr/bin/false", "failed"},
		{"finished", "/usr/bin/true", "finished"},
	} {
		job := trainJob{ID: example.id, Dir: root, Args: []string{example.command}, State: "waiting", Submitted: time.Now()}
		if err := putTraining(root, job); err != nil {
			t.Fatal(err)
		}
		if err := executeTraining(root, job); err != nil {
			t.Fatal(err)
		}
	}
	jobs, err := trainingJobs(root)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("jobs: %+v, %v", jobs, err)
	}
	byID := map[string]string{}
	for _, job := range jobs {
		byID[job.ID] = job.State
	}
	if byID["failed"] != "failed" || byID["finished"] != "finished" {
		t.Fatal(byID)
	}
	for _, name := range []string{"failed.log", "finished.log"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
}

// The coordinator processes submitted jobs in sequence, keeps failures,
// and returns only after cancellation even when the queue becomes empty.
func TestTrainingWorkerProcessesQueuedJobsInOrder(t *testing.T) {
	root := t.TempDir()
	for _, job := range []trainJob{
		{ID: "second", Sequence: 2, Dir: root, Args: []string{"/usr/bin/true"}, State: "queued"},
		{ID: "first", Sequence: 1, Dir: root, Args: []string{"/usr/bin/false"}, State: "queued"},
	} {
		if err := putTraining(root, job); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen []string
	runner := NewMocktrainingRunner(gomock.NewController(t))
	runner.EXPECT().Run(root, gomock.Any()).DoAndReturn(func(root string, job trainJob) error {
		seen = append(seen, job.ID)
		if err := executeTraining(root, job); err != nil {
			return err
		}
		if len(seen) == 2 {
			cancel()
		}
		return nil
	}).Times(2)
	if err := serveTrainingWith(ctx, root, runner); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != "first" || seen[1] != "second" {
		t.Fatal(seen)
	}
	jobs, err := trainingJobs(root)
	if err != nil || len(jobs) != 2 || jobs[0].State != "failed" || jobs[1].State != "finished" {
		t.Fatalf("%+v %v", jobs, err)
	}
}

// A child that cannot start has a failure receipt, not a zero exit code.
func TestTrainingRecordsStartFailureFromMockProcess(t *testing.T) {
	root := t.TempDir()
	job := trainJob{ID: "cannot-start", Dir: root, Args: []string{"/missing"}, State: "waiting"}
	ctrl := gomock.NewController(t)
	clock := NewMocktrainingClock(ctrl)
	clock.EXPECT().Now().Return(time.Unix(99, 0))
	factory := NewMocktrainingProcessFactory(ctrl)
	process := NewMocktrainingProcess(ctrl)
	factory.EXPECT().Make(gomock.Cond(func(got trainJob) bool { return got.ID == job.ID && got.State == "launching" }), gomock.Any()).Return(process)
	process.EXPECT().Start().Return(errors.New("launch refused"))
	if err := executeTrainingWith(root, job, factory, clock); err != nil {
		t.Fatal(err)
	}
	jobs, err := trainingJobs(root)
	if err != nil || len(jobs) != 1 || jobs[0].State != "failed" || jobs[0].Exit == nil || *jobs[0].Exit != -1 || !jobs[0].Finished.Equal(time.Unix(99, 0)) {
		t.Fatalf("%+v, %v", jobs, err)
	}
}

// A failed GPU admission returns the training lane without starting work.
func TestTrainingReleasesItsLaneWhenGPUAdmissionFails(t *testing.T) {
	root := t.TempDir()
	job := trainJob{ID: "one", Dir: root, Args: []string{"/usr/bin/true"}, State: "queued"}
	ctrl := gomock.NewController(t)
	admission := NewMocktrainingAdmission(ctrl)
	lease := NewMocktrainingLease(ctrl)
	execution := NewMocktrainingExecution(ctrl)
	gomock.InOrder(
		admission.EXPECT().Acquire(gomock.Any(), trainingLane, gomock.Any()).Return(lease, nil),
		admission.EXPECT().Acquire(gomock.Any(), gpuLane, gomock.Any()).Return(nil, errors.New("GPU unavailable")),
		lease.EXPECT().Release(errFailed),
	)
	if err := runTrainingWith(root, job, admission, execution); err == nil {
		t.Fatal("GPU refusal was ignored")
	}
	jobs, err := trainingJobs(root)
	if err != nil || len(jobs) != 1 || jobs[0].State != "waiting" {
		t.Fatalf("%+v %v", jobs, err)
	}
}
