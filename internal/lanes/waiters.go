package lanes

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Waiters observes the live, not-yet-started tickets without tidying the
// queue. A live unfinished join, changed path or unreadable entry makes the
// observation uncertain. The result is a non-atomic scan, not an admission
// lock or a consistent instant in time.
func (queue Queue) Waiters() (int, error) {
	entries, err := os.ReadDir(queue.dir)
	if err != nil {
		return 0, err
	}
	waiting := 0
	for _, entry := range entries {
		name := entry.Name()
		joining := strings.HasPrefix(name, joiningLead)
		if !joining && !strings.HasSuffix(name, ticketEnd) {
			continue
		}
		path := filepath.Join(queue.dir, name)
		flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
		f, err := os.OpenFile(path, flags, 0)
		if err != nil {
			return 0, fmt.Errorf("observe queue entry: %w", err)
		}
		funcErr := func() error {
			defer f.Close()
			st, e := f.Stat()
			if e != nil {
				return e
			}
			if !st.Mode().IsRegular() {
				return fmt.Errorf("queue entry is not a regular file")
			}
			named, e := os.Lstat(path)
			if e != nil {
				return e
			}
			if !os.SameFile(st, named) {
				return fmt.Errorf("queue entry changed")
			}
			e = queue.lock(f, syscall.LOCK_NB)
			if e == nil {
				named, e = os.Lstat(path)
				if e != nil {
					return e
				}
				if !os.SameFile(st, named) {
					return fmt.Errorf("queue entry changed")
				}
				return nil
			}
			if !errors.Is(e, syscall.EWOULDBLOCK) {
				return e
			}
			if joining {
				return fmt.Errorf("a queue entry is joining")
			}
			data, e := io.ReadAll(io.LimitReader(f, 1<<20+1))
			if e != nil {
				return e
			}
			if len(data) > 1<<20 {
				return fmt.Errorf("queue entry is too large")
			}
			named, e = os.Lstat(path)
			if e != nil {
				return e
			}
			if !os.SameFile(st, named) {
				return fmt.Errorf("queue entry changed")
			}
			live := readTicket(name, string(data))
			if live.started.IsZero() {
				waiting++
			}
			return nil
		}()
		if funcErr != nil {
			return 0, fmt.Errorf("observe %s: %w", name, funcErr)
		}
	}
	return waiting, nil
}
