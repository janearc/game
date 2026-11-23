package lanes_test

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
)

// leading is how the tests' runs name their own folders, as a mutants
// run of game names its.
const leading = "game-mutants-"

// leavesFolder, set in a holding child's environment, is the folder the
// child says it leaves.
const leavesFolder = "LANES_TEST_LEAVES"

// tidyQueue is a mutants queue on the stage that clears dead runs'
// folders, and the queue's folder.
func tidyQueue(t *testing.T) (lanes.Queue, string) {
	t.Helper()
	queue, dir := queueOn(t, staged(t))
	return queue.Tidying(leading), dir
}

// runFolder is a folder shaped as a run's own, with a copy of a tree in
// it, in a folder of the test's own.
func runFolder(t *testing.T, name string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), name)
	tree := filepath.Join(folder, "worker0")
	if err := os.MkdirAll(tree, writable); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(tree, "go.mod")
	if err := os.WriteFile(copied, []byte("module x\n"), fileMode); err != nil {
		t.Fatal(err)
	}
	markAs(t, folder, deadName)
	return folder
}

// deadName is the ticket the tests' dead run had.
const deadName = "00000000000000000001-7" // defined here

// markAs marks a run's folder as the run with that ticket marks it.
func markAs(t *testing.T, folder, name string) {
	t.Helper()
	mark := filepath.Join(folder, ".lanes-ticket")
	if err := os.WriteFile(mark, []byte(name), fileMode); err != nil {
		t.Fatal(err)
	}
}

// deadTicket puts in the queue's folder the ticket of a run that died
// leaving that folder, as kill -9 leaves one: written, and unlocked.
func deadTicket(t *testing.T, dir, leaves string) {
	t.Helper()
	if err := os.MkdirAll(dir, writable); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, deadName+".ticket")
	text := "dir /trees/slayer\npid 7\nleaves " + leaves + "\n"
	if err := os.WriteFile(path, []byte(text), fileMode); err != nil {
		t.Fatal(err)
	}
}

// gone fails the test if the path is there.
func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s is still there: %v", path, err)
	}
}

// there fails the test if the path is not.
func there(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("%s is gone: %v", path, err)
	}
}

func TestADeadRunsFolderIsCleared(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	folder := runFolder(t, leading+"dead")
	deadTicket(t, dir, folder)
	got := board(t, queue)
	gone(t, folder)
	if !strings.Contains(got, "  cleared "+folder+", left by pid 7") {
		t.Fatalf("the board after a dead run was cleared:\n%s", got)
	}
	if left := tickets(t, dir); len(left) != count.Nothing {
		t.Fatalf("the dead run's ticket is left: %v", left)
	}
}

func TestAntiALiveRunsFolderIsKept(t *testing.T) {
	t.Parallel()
	queue, _ := tidyQueue(t)
	folder := runFolder(t, leading+"live")
	seat := running(t, queue, "/trees/slayer")
	seat.Leaves(folder)
	got := board(t, queue)
	there(t, folder)
	if strings.Contains(got, "cleared") {
		t.Fatalf("a live run's folder was spoken of:\n%s", got)
	}
}

func TestAKilledRunsFolderIsClearedByTheNextLook(t *testing.T) {
	// it starts a child, so it runs alone, as TestKilledRunsTicketIsCleared
	// says why
	dir := filepath.Join(t.TempDir(), "mutants")
	queue := lanes.At(dir, lanes.Machine()).Tidying(leading)
	folder := runFolder(t, leading+"killed")
	child := exec.Command(os.Args[count.First], "-test.run=^$")
	child.Env = append(os.Environ(), holding+"="+dir,
		leavesFolder+"="+folder)
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	started(t, child)
	said := bufio.NewReader(out)
	if line, _ := said.ReadString('\n'); line != "joined\n" {
		t.Fatalf("the holding run said %q", line)
	}
	board(t, queue)
	there(t, folder)
	child.Process.Signal(syscall.SIGKILL)
	child.Wait()
	if got := board(t, queue); !strings.Contains(got, "cleared "+folder) {
		t.Fatalf("the board after the kill:\n%s", got)
	}
	gone(t, folder)
}

func TestAFolderNotShapedAsARunsIsLeft(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	folder := runFolder(t, "important")
	deadTicket(t, dir, folder)
	got := board(t, queue)
	there(t, folder)
	if !strings.Contains(got, "  left "+folder+" alone: pid 7's ticket "+
		"named it, and it is not that run's folder") {
		t.Fatalf("the board after a ticket named a stranger:\n%s", got)
	}
}

func TestAFolderWithoutTheRunsMarkIsLeft(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	unmarked := runFolder(t, leading+"unmarked")
	if err := os.Remove(filepath.Join(unmarked, ".lanes-ticket")); err != nil {
		t.Fatal(err)
	}
	deadTicket(t, dir, unmarked)
	got := board(t, queue)
	there(t, unmarked)
	if !strings.Contains(got, "left "+unmarked+" alone") {
		t.Fatalf("the board after a ticket named an unmarked folder:\n%s",
			got)
	}
}

func TestAFolderMarkedForAnotherRunIsLeft(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	other := runFolder(t, leading+"other")
	markAs(t, other, "00000000000000000002-8")
	deadTicket(t, dir, other)
	got := board(t, queue)
	there(t, other)
	if !strings.Contains(got, "left "+other+" alone") {
		t.Fatalf("the board after a ticket named another run's folder:\n%s",
			got)
	}
}

func TestAPathNotWrittenCleanIsLeft(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	folder := runFolder(t, leading+"unclean")
	unclean := filepath.Dir(folder) + "/./" + filepath.Base(folder)
	deadTicket(t, dir, unclean)
	got := board(t, queue)
	there(t, folder)
	if !strings.Contains(got, "left "+unclean+" alone") {
		t.Fatalf("the board after a ticket named an unclean path:\n%s", got)
	}
}

func TestAPathFromNowhereIsLeft(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	deadTicket(t, dir, leading+"relative")
	if got := board(t, queue); !strings.Contains(got,
		"left "+leading+"relative alone") {
		t.Fatalf("the board after a ticket named a relative path:\n%s", got)
	}
}

func TestALinkShapedAsARunsFolderIsLeft(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	target := runFolder(t, "kept")
	link := filepath.Join(t.TempDir(), leading+"link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	deadTicket(t, dir, link)
	got := board(t, queue)
	there(t, link)
	there(t, filepath.Join(target, "worker0", "go.mod"))
	if !strings.Contains(got, "left "+link+" alone") {
		t.Fatalf("the board after a ticket named a link:\n%s", got)
	}
}

func TestAFolderGoneAlreadyIsNotSpokenOf(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	folder := filepath.Join(t.TempDir(), leading+"gone")
	deadTicket(t, dir, folder)
	if got := board(t, queue); strings.Contains(got, folder) {
		t.Fatalf("a folder gone already was spoken of:\n%s", got)
	}
	if left := tickets(t, dir); len(left) != count.Nothing {
		t.Fatalf("the dead run's ticket is left: %v", left)
	}
}

func TestAFolderThatCannotBeClearedIsSaid(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	folder := runFolder(t, leading+"stuck")
	deadTicket(t, dir, folder)
	lockedOut(t, filepath.Join(folder, "worker0"), readOnly)
	got := board(t, queue)
	if !strings.Contains(got, "  could not clear "+folder+
		", left by pid 7: ") {
		t.Fatalf("the board after a folder that would not go:\n%s", got)
	}
	if left := tickets(t, dir); len(left) != count.Nothing {
		t.Fatalf("a folder that would not go kept its ticket: %v", left)
	}
}

func TestAQueueNotTidyingLeavesEveryFolder(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	folder := runFolder(t, leading+"untidy")
	deadTicket(t, dir, folder)
	got := board(t, queue)
	there(t, folder)
	if strings.Contains(got, folder) {
		t.Fatalf("a queue told of no folders spoke of one:\n%s", got)
	}
}

func TestAnUnreadableDeadTicketIsStillCleared(t *testing.T) {
	t.Parallel()
	queue, dir := tidyQueue(t)
	if err := os.MkdirAll(dir, writable); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "00000000000000000001-7.ticket")
	if err := os.WriteFile(path, []byte("\x00\xff garbled"),
		fileMode); err != nil {
		t.Fatal(err)
	}
	if got := board(t, queue); got !=
		"mutants: 1 lane, 0 running, 0 waiting, at most 3" {
		t.Fatalf("the board after a garbled dead ticket:\n%s", got)
	}
	gone(t, path)
}
