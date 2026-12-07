package lanes

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/janearc/game/internal/count"
)

// Standing is a queue as one run sees it: its lanes, the runs in them,
// and those waiting ahead of it in the order they joined. Runs that
// joined after it are not its concern. As anyone sees it, every run
// waiting is ahead.
//
// cleared is what was said of dead runs' folders as the queue was read.
type Standing struct {
	kind    string
	lanes   int
	most    int
	now     time.Time
	running []ticket
	ahead   []ticket
	mine    bool
	waited  time.Duration
	cleared []string
	// opened is whether the run measured room for another lane and took
	// it, measured what it found when it looked, and taken whether the
	// run now has its lane.
	opened   bool
	measured string
	taken    bool
	// note is what the queue says of its least file when it passes it
	// over or holds it to the most, and nothing when the file is well.
	note string
}

// noted is the note on the queue's least file as a line, and nothing when
// there is none.
func (standing Standing) noted() []string {
	if standing.note == "" {
		return nil
	}
	return []string{"  " + standing.note}
}

// atLeast says how many lanes the queue keeps open without measuring when
// that is more than the one, with the comma that follows it.
func (standing Standing) atLeast() string {
	if standing.lanes <= oneLane {
		return ""
	}
	return fmt.Sprintf("at least %d, ", standing.lanes)
}

// first is whether the run waits behind nobody: it is next for a lane.
func (standing Standing) first() bool {
	return count.None(len(standing.ahead))
}

// mayOpen is whether a run first in line may measure the machine for
// another lane: every lane open is taken, and the queue has not opened as
// many as it may.
func (standing Standing) mayOpen() bool {
	busy := len(standing.running)
	return busy >= standing.lanes && busy < standing.most
}

// place puts a live ticket where it stands beside the run's own. The
// tickets come in the order they joined.
func (standing *Standing) place(run ticket, mine string) {
	switch {
	case run.name == mine:
		standing.mine = true
	case !run.started.IsZero():
		standing.running = append(standing.running, run)
	case standing.mine:
		// joined after the run, so it waits behind and is passed over
	default:
		standing.ahead = append(standing.ahead, run)
	}
}

// front is the ticket a run waits on when it is not first: the last one
// waiting ahead of it.
func (standing Standing) front() ticket {
	return standing.ahead[count.Last(len(standing.ahead))]
}

// left is about how long a running run has still to go, and whether
// that is known: at its pace so far when it has finished mutants, else
// what its estimate leaves, else what its tree's last run leaves.
func (run ticket) left(now time.Time) (time.Duration, bool) {
	ran := now.Sub(run.started)
	switch {
	case count.Positive(run.done) && run.total > run.done:
		pace := ran / time.Duration(run.done)
		return pace * time.Duration(run.total-run.done), true
	case run.bound > noTime:
		return max(noTime, run.bound-ran), true
	case run.took > noTime:
		return max(noTime, run.took-ran), true
	}
	return noTime, false
}

// wait is about how long until the run starts, and whether every run it
// waits on has said how long it takes. Runs start in the order they
// joined, each when a lane is free. A run that has not said never lets go
// of its lane here, so a wait that needs it counts only the runs before.
func (standing Standing) wait() (time.Duration, bool) {
	var ends []time.Duration
	for _, run := range standing.running {
		if left, sure := run.left(standing.now); sure {
			ends = append(ends, left)
		}
	}
	// a lane opened past the first is held by a run in it, so there are
	// more runs than the lanes open from the start, and none free
	free := max(count.Nothing, standing.lanes-len(standing.running))
	start := noTime
	for at := range count.Next(len(standing.ahead)) {
		for free < count.One {
			if count.None(len(ends)) {
				return start, false
			}
			slices.Sort(ends)
			start = max(start, ends[count.First])
			ends = ends[count.One:]
			free++
		}
		if at == len(standing.ahead) {
			break
		}
		free--
		if took := standing.ahead[at].took; took > noTime {
			ends = append(ends, start+took)
		}
	}
	return start, true
}

// Lines is the standing as a waiting run is told it: the lanes taken, a
// line for each run ahead of it, and about when it starts. Once its lane
// is open it is a line saying so.
func (standing Standing) Lines() []string {
	var lines []string
	if standing.taken {
		lines = []string{fmt.Sprintf(
			"lanes: your %s lane is open after a wait of %s",
			standing.kind, about(standing.waited))}
		lines = append(lines, standing.noted()...)
		return append(lines, standing.found()...)
	}
	ahead := len(standing.running) + len(standing.ahead)
	lines = []string{fmt.Sprintf(
		"lanes: the %s lane is taken; %s ahead of you", standing.kind,
		runs(ahead))}
	lines = append(lines, standing.noted()...)
	lines = append(lines, standing.each()...)
	lines = append(lines, standing.found()...)
	return append(lines, "  "+standing.starting())
}

// found is what the run found when it measured the machine for another
// lane, as a line, and nothing when it did not measure.
func (standing Standing) found() []string {
	if standing.measured == "" {
		return nil
	}
	return []string{"  " + standing.measured}
}

// Board is the standing as anyone is shown it: the lanes, how many run
// and wait, the fewest lanes the queue keeps open when that is more than
// one, the most it may open, and a line for each.
func (standing Standing) Board() []string {
	lines := []string{fmt.Sprintf("%s: %s, %d running, %d waiting, "+
		"%sat most %d", standing.kind, plural(standing.lanes, "lane"),
		len(standing.running), len(standing.ahead), standing.atLeast(),
		standing.most)}
	lines = append(lines, standing.noted()...)
	lines = append(lines, standing.each()...)
	for _, run := range standing.ahead {
		if run.approval != "" {
			lines = append(lines, "  waiting list is in join order; "+
				"priority requests may change admission")
			break
		}
	}
	return lines
}

// each is a line for each run running and each waiting ahead, and one
// for each dead run's folder cleared or left as the queue was read.
func (standing Standing) each() []string {
	var lines []string
	for _, run := range standing.running {
		lines = append(lines, "  running: "+run.running(standing.now))
	}
	for _, run := range standing.ahead {
		lines = append(lines, "  waiting: "+run.waiting(standing.now))
	}
	for _, said := range standing.cleared {
		lines = append(lines, "  "+said)
	}
	return lines
}

// starting says about when the run starts, or why that is not known.
func (standing Standing) starting() string {
	wait, known := standing.wait()
	switch {
	case known:
		return "you start in " + roughly(wait)
	case wait > noTime:
		return "you start in " + roughly(wait) + ", counting " +
			"only the runs ahead that have said how long they take"
	}
	return "how long you wait is not known yet: " +
		"a run ahead has not said how long it takes"
}

// running describes a run in a lane: who it is, how far it has got and
// about how long it has left.
func (run ticket) running(now time.Time) string {
	parts := run.who()
	if count.Positive(run.total) {
		parts = append(parts, fmt.Sprintf("%d of %d mutants",
			run.done, run.total))
	}
	ran := about(now.Sub(run.started))
	parts = append(parts, "running for "+ran)
	if left, known := run.left(now); known {
		parts = append(parts, roughly(left)+" left")
	} else {
		parts = append(parts, "no estimate yet")
	}
	return strings.Join(parts, ", ")
}

// waiting describes a run waiting for a lane: who it is, how long it
// has waited and how long its tree's last run took.
func (run ticket) waiting(now time.Time) string {
	waited := about(now.Sub(run.joined))
	parts := append(run.who(), "waiting for "+waited)
	if run.approval != "" {
		parts = append(parts, "priority requested")
	}
	if run.took > noTime {
		parts = append(parts, "its last run took "+about(run.took))
	}
	return strings.Join(parts, ", ")
}

// who is the tree a run is of, or the command it is and its tree, its
// pid, and its workers or that it is a bench.
func (run ticket) who() []string {
	what := run.dir
	if run.command != "" {
		what = run.command + " in " + run.dir
	}
	parts := []string{what, fmt.Sprintf("pid %d", run.pid)}
	switch {
	case run.bench:
		parts = append(parts, "a bench")
	case count.Positive(run.workers):
		parts = append(parts, plural(run.workers, "worker"))
	}
	return parts
}

// runs is how many runs, said as a count of them.
func runs(many int) string {
	return plural(many, "run")
}

// plural is a count and its noun, the noun with an s but for one.
func plural(many int, noun string) string {
	if many == count.One {
		return fmt.Sprintf("%d %s", many, noun)
	}
	return fmt.Sprintf("%d %ss", many, noun)
}

// roughly is an estimate as a person is told it: about so many minutes,
// or under a minute, which needs no about.
func roughly(span time.Duration) string {
	if span < time.Minute {
		return about(span)
	}
	return "about " + about(span)
}

// about is a time as a person is told it: to the minute, and under a
// minute as that.
func about(span time.Duration) string {
	if span < time.Minute {
		return "under a minute"
	}
	span = span.Round(time.Minute)
	hours, minutes := span/time.Hour, span%time.Hour/time.Minute
	switch {
	case count.None(int(hours)):
		return fmt.Sprintf("%dm", minutes)
	case count.None(int(minutes)):
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dh%dm", hours, minutes)
}
