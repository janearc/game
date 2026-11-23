package lanes

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/janearc/game/internal/count"
)

// ticket is one run's place in a queue as its file says it: the tree,
// the command when the run is one, the pid and workers, when it joined
// and started, and how far it has got.
//
// took is how long its last finished run here took, from the queue's own
// record, and is nothing when there was none.
type ticket struct {
	name      string
	dir       string
	command   string
	pid       int
	workers   int
	bench     bool
	joined    time.Time
	started   time.Time
	total     int
	done      int
	bound     time.Duration
	took      time.Duration
	leaves    string
	protocol  int
	approval  string
	signature string
	argv      string
}

// the words of a ticket's lines, each a word and the rest of its line.
const (
	dirWord       = "dir"     // defined here
	commandWord   = "command" // defined here
	pidWord       = "pid"     // defined here
	workersWord   = "workers" // defined here
	benchWord     = "bench"   // defined here
	joinedWord    = "joined"  // defined here
	startedWord   = "started" // defined here
	totalWord     = "total"   // defined here
	doneWord      = "done"    // defined here
	boundWord     = "bound"   // defined here
	tookWord      = "took"    // defined here
	leavesWord    = "leaves"  // defined here
	protocolWord  = "priority-protocol"
	approvalWord  = "priority-approval"
	signatureWord = "priority-signature"
	argvWord      = "priority-argv"
)

// text is the ticket as its file holds it: a line a field, and no line
// for a field it does not have yet.
func (run ticket) text() string {
	joined := run.joined.Format(time.RFC3339Nano)
	lines := []string{
		dirWord + " " + run.dir,
		pidWord + " " + strconv.Itoa(run.pid),
		workersWord + " " + strconv.Itoa(run.workers),
		joinedWord + " " + joined,
	}
	// A running priority-aware ticket keeps its immutable start line first.
	// Progress rewrites therefore cannot briefly appear as waiting tickets.
	if run.protocol != 0 && !run.started.IsZero() {
		started := startedWord + " " + run.started.Format(time.RFC3339Nano)
		lines = append([]string{started}, lines...)
	}
	if run.protocol != 0 {
		lines = append(lines, protocolWord+" "+strconv.Itoa(run.protocol))
	}
	if run.approval != "" {
		lines = append(lines, approvalWord+" "+run.approval,
			signatureWord+" "+run.signature, argvWord+" "+run.argv)
	}
	if run.command != "" {
		lines = append(lines, commandWord+" "+run.command)
	}
	if run.bench {
		lines = append(lines, benchWord+" yes")
	}
	if run.leaves != "" {
		lines = append(lines, leavesWord+" "+run.leaves)
	}
	if run.protocol == 0 && !run.started.IsZero() {
		started := run.started.Format(time.RFC3339Nano)
		lines = append(lines, startedWord+" "+started)
	}
	if count.Positive(run.total) {
		lines = append(lines,
			totalWord+" "+strconv.Itoa(run.total),
			doneWord+" "+strconv.Itoa(run.done),
			boundWord+" "+run.bound.String())
	}
	return strings.Join(lines, "\n") + "\n"
}

// readTicket reads a ticket's file. A line it cannot read is passed over,
// so a ticket caught while its run rewrites it reads as having less.
func readTicket(name, text string) ticket {
	run := ticket{name: name}
	for line := range strings.SplitSeq(text, "\n") {
		word, value, _ := strings.Cut(line, " ")
		run.read(word, value)
	}
	return run
}

// read sets the field the word names from the rest of its line.
func (run *ticket) read(word, value string) {
	switch word {
	case dirWord:
		run.dir = value
	case commandWord:
		run.command = value
	case pidWord:
		run.pid, _ = strconv.Atoi(value)
	case workersWord:
		run.workers, _ = strconv.Atoi(value)
	case benchWord:
		run.bench = value == "yes"
	case joinedWord:
		run.joined, _ = time.Parse(time.RFC3339Nano, value)
	case startedWord:
		run.started, _ = time.Parse(time.RFC3339Nano, value)
	case totalWord:
		run.total, _ = strconv.Atoi(value)
	case doneWord:
		run.done, _ = strconv.Atoi(value)
	case boundWord:
		run.bound, _ = time.ParseDuration(value)
	case leavesWord:
		run.leaves = value
	case protocolWord:
		run.protocol, _ = strconv.Atoi(value)
	case approvalWord:
		run.approval = value
	case signatureWord:
		run.signature = value
	case argvWord:
		run.argv = value
	}
}

// timedAs is what a run's time is kept under: its tree, and its command
// too when the run is one, since two commands in a tree take their own
// times.
func (run ticket) timedAs() string {
	if run.command == "" {
		return run.dir
	}
	return run.dir + " :: " + run.command
}

// tookPath is where the queue keeps how long a run's last finished run
// took: a file named for what it is timed as, so a folder renamed is a
// tree anew.
func (queue Queue) tookPath(timed string) string {
	sum := sha256.Sum256([]byte(timed))
	return filepath.Join(queue.dir, tookFolder, hex.EncodeToString(sum[:]))
}

// keepTook writes down how long the run took.
func (queue Queue) keepTook(timed string, took time.Duration) error {
	err := os.MkdirAll(filepath.Join(queue.dir, tookFolder), folderMode)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("%s %s\n%s %s\n", tookWord, took, dirWord, timed)
	return os.WriteFile(queue.tookPath(timed), []byte(text), fileMode)
}

// took is how long the last finished run timed so took, or nothing when
// none is written down or what is written cannot be read.
func (queue Queue) took(timed string) time.Duration {
	// a time that cannot be read says nothing, and nothing is no time
	text, _ := os.ReadFile(queue.tookPath(timed))
	first, _, _ := strings.Cut(string(text), "\n")
	word, value, _ := strings.Cut(first, " ")
	took, err := time.ParseDuration(value)
	if word != tookWord || err != nil {
		return noTime
	}
	return took
}

// noTime is a time of nothing: what a run not yet timed has taken. It's
// defined by time.Duration: its zero is no time at all.
const noTime = time.Duration(0)
