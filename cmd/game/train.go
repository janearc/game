package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
	"golang.org/x/sys/unix"
)

// trainJob is a durable receipt. A running or launching job is never
// retried automatically after its worker disappears.
type trainJob struct {
	Sequence     uint64    `json:"sequence"`
	ID           string    `json:"id"`
	Dir          string    `json:"directory"`
	Args         []string  `json:"args"`
	Model        string    `json:"model,omitempty"`
	Manifest     string    `json:"manifest,omitempty"`
	Artifacts    string    `json:"artifacts,omitempty"`
	Env          []string  `json:"environment"`
	State        string    `json:"state"`
	Submitted    time.Time `json:"submitted"`
	Started      time.Time `json:"started,omitempty"`
	Finished     time.Time `json:"finished,omitempty"`
	PID          int       `json:"pid,omitempty"`
	UnknownChild bool      `json:"unknown_child,omitempty"`
	Exit         *int      `json:"exit_code,omitempty"`
	Error        string    `json:"error,omitempty"`
}

// trainRoot is the directory that holds the training queue's receipts.
func trainRoot() (string, error) {
	if override := os.Getenv("GAME_TRAINING_DIR"); override != "" {
		if !filepath.IsAbs(override) {
			return "", errors.New("GAME_TRAINING_DIR must be absolute")
		}
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "game", "training"), nil
}

// trainVerb is game train: submit, status, serve, resolve or retry.
func trainVerb(_ repo.Repo, cfg config.Config, call pzm.Call) error {
	args := call.Args()
	if len(args) == 0 {
		return errors.New("train wants submit, status, serve or retry")
	}
	root, err := trainRoot()
	if err != nil {
		return err
	}
	switch args[0] {
	case "submit":
		if len(args) < 2 {
			return errors.New("train submit wants a command after --")
		}
		return submitTraining(root, args[1:], call.Value("model"),
			call.Value("manifest"), call.Value("artifacts"), call.Out())
	case "status":
		if len(args) != 1 {
			return errors.New("train status takes no arguments")
		}
		if call.On("json") {
			return trainingStatusJSON(root, call.Out())
		}
		return trainingStatus(root, call.Out())
	case "serve":
		if len(args) != 1 {
			return errors.New("train serve takes no arguments")
		}
		return serveTraining(root, lanesOf(cfg))
	case "resolve":
		if len(args) != 2 || !call.On("stopped") {
			return errors.New("train resolve wants a job ID and " +
				"--stopped after checking all descendants")
		}
		return resolveTraining(root, args[1], call.Out())
	case "retry":
		if len(args) != 2 {
			return errors.New("train retry wants a job ID")
		}
		return retryTraining(root, args[1:], call.Out())
	default:
		return fmt.Errorf("train: unknown action %q", args[0])
	}
}

// trainingLock takes a file lock named in the queue directory, waiting for
// it only when blocking is set.
func trainingLock(root, name string, blocking bool) (*os.File, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(root, name), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	flags := unix.LOCK_EX
	if !blocking {
		flags |= unix.LOCK_NB
	}
	if err := unix.Flock(int(f.Fd()), flags); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// trainingFile is the path of the receipt for the job with this id.
func trainingFile(root, id string) string {
	return filepath.Join(root, id+".json")
}

// putTraining replaces a complete receipt, leaving the old copy on failure.
func putTraining(root string, job trainJob) error {
	raw, err := json.MarshalIndent(job, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".training-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(append(raw, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, trainingFile(root, job.ID))
}

// trainingJobs reads every receipt in the queue directory, in queue order.
func trainingJobs(root string) ([]trainJob, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var jobs []trainJob
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			return nil, err
		}
		var job trainJob
		if err := json.Unmarshal(raw, &job); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if job.ID == "" || entry.Name() != job.ID+".json" {
			return nil, fmt.Errorf("invalid training receipt %s", entry.Name())
		}
		jobs = append(jobs, job)
	}
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].Sequence != jobs[j].Sequence {
			return jobs[i].Sequence < jobs[j].Sequence
		}
		if !jobs[i].Submitted.Equal(jobs[j].Submitted) {
			return jobs[i].Submitted.Before(jobs[j].Submitted)
		}
		return jobs[i].ID < jobs[j].ID
	})
	return jobs, nil
}

// trainingEnvironment is the part of the environment a job keeps.
func trainingEnvironment() []string {
	var env []string
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		switch {
		case key == "HOME", key == "USER", key == "LOGNAME", key == "PATH",
			key == "TMPDIR", key == "VIRTUAL_ENV", key == "PYTHONPATH",
			key == "KEEL_SID", key == "CODEX_THREAD_ID", key == "LANG",
			strings.HasPrefix(key, "SLAYER_"), strings.HasPrefix(key, "MLX_"):
			env = append(env, item)
		}
	}
	return env
}

// submitTraining saves a queued receipt for the command and starts a worker.
func submitTraining(root string, args []string, model, manifest,
	artifacts string, out io.Writer) error {
	lock, err := trainingLock(root, "queue.lock", true)
	if err != nil {
		return err
	}
	defer lock.Close()
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	path, err := exec.LookPath(args[0])
	if err != nil {
		return err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	jobs, err := trainingJobs(root)
	if err != nil {
		return err
	}
	var sequence uint64
	for _, previous := range jobs {
		if previous.Sequence > sequence {
			sequence = previous.Sequence
		}
	}
	if sequence == ^uint64(0) {
		return errors.New("training sequence exhausted")
	}
	for _, path := range []string{manifest, artifacts} {
		if path != "" && !filepath.IsAbs(path) {
			return errors.New("manifest and artifacts must be absolute paths")
		}
	}
	var entropy [8]byte
	if _, err = rand.Read(entropy[:]); err != nil {
		return err
	}
	job := trainJob{Sequence: sequence + 1, ID: hex.EncodeToString(entropy[:]),
		Dir: dir, Args: slices.Clone(args), Model: model,
		Manifest: manifest, Artifacts: artifacts,
		Env: trainingEnvironment(), State: "queued",
		Submitted: time.Now().UTC()}
	job.Args[0] = path
	if err := putTraining(root, job); err != nil {
		return err
	}
	if err := startTrainingWorker(root); err != nil {
		return fmt.Errorf("job %s saved, worker not started: %w", job.ID, err)
	}
	_, err = fmt.Fprintf(out, "training %s queued\n", job.ID)
	return err
}

// startTrainingWorker starts a detached contender. A worker lock makes all
// contenders except one leave immediately; submissions can outlive a shell.
func startTrainingWorker(root string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(root, "worker.log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(exe, "train", "serve")
	// A detached worker must never inherit a submitting process's lane.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, laneMark+"=")
	})
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// trainingStatus prints the worker's state and one line for each job.
func trainingStatus(root string, out io.Writer) error {
	jobs, err := trainingJobs(root)
	if err != nil {
		return err
	}
	worker := "stopped"
	if f, e := trainingLock(root, "worker.lock", false); e != nil {
		if errors.Is(e, unix.EWOULDBLOCK) || errors.Is(e, unix.EAGAIN) {
			worker = "running"
		} else {
			worker = "unknown"
		}
	} else {
		_ = f.Close()
	}
	if _, err = fmt.Fprintf(out, "worker: %s\n", worker); err != nil {
		return err
	}
	for _, job := range jobs {
		_, err := fmt.Fprintf(out,
			"%s %s %s log=%s model=%s manifest=%s artifacts=%s\n",
			job.ID, job.State, strings.Join(job.Args, " "),
			filepath.Join(root, job.ID+".log"),
			job.Model, job.Manifest, job.Artifacts)
		if err != nil {
			return err
		}
	}
	if len(jobs) == 0 {
		_, err = fmt.Fprintln(out, "no training jobs")
	}
	return err
}

// trainingRunner is the boundary between queue order and resource admission.
type trainingRunner interface {
	Run(root string, job trainJob) error
}

// nativeTrainingRunner runs a training job in the lanes the config knows.
type nativeTrainingRunner struct{ known laneSet }

// Run runs the job, taking its lanes from those the runner knows.
func (runner nativeTrainingRunner) Run(root string, job trainJob) error {
	return runTraining(root, job, runner.known)
}

// serveTraining runs the queued training jobs, in the lanes known.
func serveTraining(root string, known laneSet) error {
	return serveTrainingWith(context.Background(), root,
		nativeTrainingRunner{known: known})
}

// serveTrainingWith is the worker loop: it runs queued jobs through the
// runner, one at a time, and stops on an interrupted job.
func serveTrainingWith(ctx context.Context, root string,
	runner trainingRunner) error {
	worker, err := trainingLock(root, "worker.lock", false)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return nil
	}
	if err != nil {
		return err
	}
	defer worker.Close()
	pidFile := filepath.Join(root, "worker.pid")
	pid := []byte(strconv.Itoa(os.Getpid()) + "\n")
	if err := os.WriteFile(pidFile, pid, 0600); err != nil {
		return err
	}
	defer os.Remove(pidFile)
	for {
		if ctx.Err() != nil {
			return nil
		}
		jobs, err := trainingJobs(root)
		if err != nil {
			return err
		}
		var next *trainJob
		for i := range jobs {
			switch jobs[i].State {
			case "waiting", "launching", "running":
				job := jobs[i]
				job.UnknownChild = job.State == "launching" && job.PID == 0
				job.Error = "worker stopped before recording completion"
				job.State = "interrupted"
				if err := putTraining(root, job); err != nil {
					return err
				}
				return fmt.Errorf("job %s interrupted; "+
					"resolve before continuing", job.ID)
			case "interrupted":
				return fmt.Errorf("job %s interrupted; "+
					"resolve before continuing", jobs[i].ID)
			case "queued":
				if next == nil {
					next = &jobs[i]
				}
			}
		}
		if next == nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if err := runner.Run(root, *next); err != nil {
			return err
		}
	}
}

// trainingLease is a held lane, given back with the job's outcome.
type trainingLease interface {
	// Release gives the lane back, noting how the job ended.
	Release(error)
}

// trainingAdmission separates lane acquisition from queue and child behavior.
type trainingAdmission interface {
	Acquire(ctx context.Context, kind string,
		run lanes.Run) (trainingLease, error)
}

// nativeTrainingLease is a lease on one of game's own lanes.
type nativeTrainingLease struct{ lane *lane }

// Release gives the lane back, noting how the job ended.
func (l nativeTrainingLease) Release(err error) { l.lane.after(err) }

// nativeTrainingAdmission takes game's own lanes, of those it knows.
type nativeTrainingAdmission struct{ known laneSet }

// Acquire takes a lane of that kind, waiting for it.
func (admission nativeTrainingAdmission) Acquire(ctx context.Context,
	kind string, run lanes.Run) (trainingLease, error) {
	held, err := takeLaneIn(ctx, admission.known, kind, run, os.Stderr)
	if err != nil {
		return nil, err
	}
	return nativeTrainingLease{held}, nil
}

// trainingExecution runs a job's child process once its lanes are held.
type trainingExecution interface {
	// Execute runs the job and records its receipt.
	Execute(root string, job trainJob) error
}

// nativeTrainingExecution runs jobs as real child processes.
type nativeTrainingExecution struct{}

// Execute runs the job as a child process.
func (nativeTrainingExecution) Execute(root string, job trainJob) error {
	return executeTraining(root, job)
}

// runTraining runs one training job in the lanes known.
func runTraining(root string, job trainJob, known laneSet) error {
	admission := nativeTrainingAdmission{known: known}
	return runTrainingWith(root, job, admission, nativeTrainingExecution{})
}

// runTrainingWith waits for the training and GPU lanes, then runs the job.
func runTrainingWith(root string, job trainJob, admission trainingAdmission,
	execution trainingExecution) error {
	job.State = "waiting"
	if err := putTraining(root, job); err != nil {
		return err
	}
	run := lanes.Commanding(job.Dir, strings.Join(job.Args, " "))
	training, err := admission.Acquire(context.Background(), trainingLane, run)
	if err != nil {
		return err
	}
	outcome := errFailed
	defer func() { training.Release(outcome) }()
	gpu, err := admission.Acquire(context.Background(), gpuLane, run)
	if err != nil {
		return err
	}
	defer func() { gpu.Release(outcome) }()
	if err := execution.Execute(root, job); err != nil {
		return err
	}
	jobs, err := trainingJobs(root)
	if err != nil {
		return err
	}
	for _, finished := range jobs {
		if finished.ID == job.ID && finished.State == "finished" {
			outcome = nil
			break
		}
	}
	return nil
}

// trainingClock permits deterministic timestamps without changing the host
// clock.
type trainingClock interface {
	// Now is the current time.
	Now() time.Time
}

// nativeTrainingClock reads the host clock.
type nativeTrainingClock struct{}

// Now is the host's time, in UTC.
func (nativeTrainingClock) Now() time.Time { return time.Now().UTC() }

// trainingProcess and trainingProcessFactory isolate subprocess behavior.
type trainingProcess interface {
	// Start launches the process.
	Start() error
	// PID is the process id, once started.
	PID() int
	// Wait blocks until the process ends.
	Wait() error
}

// trainingProcessFactory makes the process for a job.
type trainingProcessFactory interface {
	// Make builds a process that writes to out.
	Make(job trainJob, out io.Writer) trainingProcess
}

// nativeTrainingProcess is a real child process.
type nativeTrainingProcess struct{ command *exec.Cmd }

// Start launches the child.
func (p nativeTrainingProcess) Start() error { return p.command.Start() }

// PID is the child's process id.
func (p nativeTrainingProcess) PID() int { return p.command.Process.Pid }

// Wait blocks until the child ends.
func (p nativeTrainingProcess) Wait() error { return p.command.Wait() }

// nativeTrainingProcessFactory makes real child processes.
type nativeTrainingProcessFactory struct{}

// Make builds the child for the job, writing to out.
func (nativeTrainingProcessFactory) Make(job trainJob,
	out io.Writer) trainingProcess {
	cmd := exec.Command(job.Args[0], job.Args[1:]...)
	cmd.Dir = job.Dir
	cmd.Env = append(slices.Clone(job.Env),
		"GAME_LANES="+os.Getenv("GAME_LANES"))
	cmd.Stdout, cmd.Stderr = out, out
	return nativeTrainingProcess{command: cmd}
}

// executeTraining runs inside the worker's admitted training and GPU lanes.
func executeTraining(root string, job trainJob) error {
	return executeTrainingWith(root, job, nativeTrainingProcessFactory{},
		nativeTrainingClock{})
}

// executeTrainingWith runs the job's process and records each state change.
func executeTrainingWith(root string, job trainJob,
	factory trainingProcessFactory, clock trainingClock) error {
	log, err := os.OpenFile(filepath.Join(root, job.ID+".log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	job.State = "launching"
	if err := putTraining(root, job); err != nil {
		return err
	}
	process := factory.Make(job, log)
	if err := process.Start(); err != nil {
		code := -1
		job.State, job.Error = "failed", err.Error()
		job.Finished, job.Exit = clock.Now(), &code
		return putTraining(root, job)
	}
	job.State, job.PID, job.Started = "running", process.PID(), clock.Now()
	if err := putTraining(root, job); err != nil {
		_ = process.Wait()
		return err
	}
	err = process.Wait()
	job.Finished = clock.Now()
	job.State = "finished"
	code := 0
	job.Exit = &code
	if err != nil {
		job.State, job.Error = "failed", err.Error()
		var exited *exec.ExitError
		if errors.As(err, &exited) {
			code = exited.ExitCode()
		} else {
			code = -1
		}
	}
	return putTraining(root, job)
}

// retryTraining queues a failed or interrupted job again, after checking
// that nothing of the old run is still alive.
func retryTraining(root string, args []string, out io.Writer) error {
	lock, err := trainingLock(root, "queue.lock", true)
	if err != nil {
		return err
	}
	defer lock.Close()
	jobs, err := trainingJobs(root)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if job.ID != args[0] {
			continue
		}
		if job.State != "failed" && job.State != "interrupted" {
			return fmt.Errorf("job %s is %s; it cannot be retried", job.ID, job.State)
		}
		if job.State == "interrupted" {
			worker, err := trainingLock(root, "worker.lock", true)
			if err != nil {
				return err
			}
			if err := worker.Close(); err != nil {
				return err
			}
		}
		if job.UnknownChild {
			return fmt.Errorf("job %s may have an unidentified live "+
				"child; inspect it before resolving", job.ID)
		}
		if job.PID > 0 {
			err := syscall.Kill(job.PID, 0)
			if err == nil || !errors.Is(err, syscall.ESRCH) {
				return fmt.Errorf("job process %d may still be alive",
					job.PID)
			}
		}
		job.State, job.PID, job.Exit, job.Error = "queued", 0, nil, ""
		job.Started, job.Finished = time.Time{}, time.Time{}
		job.Submitted = time.Now().UTC()
		for _, previous := range jobs {
			if previous.Sequence >= job.Sequence {
				job.Sequence = previous.Sequence + 1
			}
		}
		if err := putTraining(root, job); err != nil {
			return err
		}
		if err := startTrainingWorker(root); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "training %s queued again\n", job.ID)
		return err
	}
	return fmt.Errorf("no training job %q", args[0])
}

// resolveTraining records the operator's confirmation that an uncertain
// process and all of its descendants are stopped; it never signals a PID.
func resolveTraining(root, id string, out io.Writer) error {
	worker, err := trainingLock(root, "worker.lock", false)
	if err != nil {
		return fmt.Errorf("training worker may be active: %w", err)
	}
	defer worker.Close()
	lock, err := trainingLock(root, "queue.lock", true)
	if err != nil {
		return err
	}
	defer lock.Close()
	jobs, err := trainingJobs(root)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if job.ID != id {
			continue
		}
		if job.State != "interrupted" {
			return fmt.Errorf("job %s is %s, not interrupted", id, job.State)
		}
		if job.PID > 0 {
			err := syscall.Kill(job.PID, 0)
			if err == nil || !errors.Is(err, syscall.ESRCH) {
				return fmt.Errorf("job process %d may still be alive",
					job.PID)
			}
		}
		job.State, job.UnknownChild = "failed", false
		job.Error = "operator confirmed process and descendants stopped"
		job.Finished = time.Now().UTC()
		if err := putTraining(root, job); err != nil {
			return err
		}
		if err := lock.Close(); err != nil {
			return err
		}
		if err := worker.Close(); err != nil {
			return err
		}
		if err := startTrainingWorker(root); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out,
			"training %s resolved; use retry to run it again\n", id)
		return err
	}
	return fmt.Errorf("no training job %q", id)
}

// trainingStatusJSON omits the saved environment from the public report.
func trainingStatusJSON(root string, out io.Writer) error {
	jobs, err := trainingJobs(root)
	if err != nil {
		return err
	}
	type shown struct {
		ID        string    `json:"id"`
		State     string    `json:"state"`
		Exit      *int      `json:"exit_code,omitempty"`
		Args      []string  `json:"args"`
		Submitted time.Time `json:"submitted"`
		Started   time.Time `json:"started,omitempty"`
		Log       string    `json:"log"`
		Model     string    `json:"model,omitempty"`
		Manifest  string    `json:"manifest,omitempty"`
		Artifacts string    `json:"artifacts,omitempty"`
	}
	rows := make([]shown, 0, len(jobs))
	for _, job := range jobs {
		rows = append(rows, shown{job.ID, job.State, job.Exit, job.Args,
			job.Submitted, job.Started, filepath.Join(root, job.ID+".log"),
			job.Model, job.Manifest, job.Artifacts})
	}
	return json.NewEncoder(out).Encode(rows)
}
