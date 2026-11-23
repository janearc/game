package lanes

import (
	"os"
	"syscall"
	"time"

	"github.com/janearc/game/internal/count"
)

// System is what a queue asks of the machine: the time, a wait, a lock
// on a ticket, and a ticket's file written whole. Machine is the
// machine's own. The tests stand in for it with a clock they move and
// with locks and writes that fail as the machine's seldom do.
type System interface {
	// Now is the time.
	Now() time.Time
	// After gives the time once that long has passed.
	After(span time.Duration) <-chan time.Time
	// Flock is flock(2) on the file descriptor.
	Flock(fd int, how int) error
	// Rewrite writes from offset zero before truncating. An unchanged prefix
	// stays readable throughout the rewrite, including if it is interrupted.
	Rewrite(file *os.File, text []byte) error
	// Load is how loaded the machine is now: its load average over the
	// last minute, how many cores it has, and how much of its memory is
	// free, in percent.
	Load() (average float64, cores int, free int, err error)
}

// Machine is the machine's own clock, locks and files.
func Machine() System {
	return machine{}
}

// machine is the System the machine gives.
type machine struct{}

// Now is the machine's time.
func (machine) Now() time.Time {
	return time.Now()
}

// After is the machine's wait.
func (machine) After(span time.Duration) <-chan time.Time {
	return time.After(span)
}

// Flock is the machine's flock(2).
func (machine) Flock(fd int, how int) error {
	return syscall.Flock(fd, how)
}

// Rewrite writes text from the file's start and then cuts the file to
// it, so the file is never empty for a reader who comes between, nor for
// a run killed between.
func (machine) Rewrite(file *os.File, text []byte) error {
	if _, err := file.WriteAt(text, int64(count.Nothing)); err != nil {
		return err
	}
	size := len(text)
	return file.Truncate(int64(size))
}
