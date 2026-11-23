package lanes

import (
	"errors"
	"fmt"
	"os"
)

// HandoffFiles gives a trusted child the existing locked file descriptions.
// Passing the returned files via exec.Cmd.ExtraFiles preserves the locks;
// reopening their names would not. Both files must remain held together.
func (seat *Seat) HandoffFiles() (*os.File, *os.File, error) {
	if seat == nil || seat.file == nil || seat.lane == nil {
		return nil, nil, fmt.Errorf("no owned lane to hand off")
	}
	return seat.file, seat.lane, nil
}

// Relinquish closes this seat's copies after starting a recipient. It leaves
// the ticket named for Game's stale-ticket cleanup after the last holder dies.
// It must not be used to hand off work that has not inherited both files.
func (seat *Seat) Relinquish() error {
	if seat == nil || seat.file == nil || seat.lane == nil {
		return fmt.Errorf("no owned lane to relinquish")
	}
	seat.abandon()
	lane, ticket := seat.lane, seat.file
	seat.lane, seat.file = nil, nil
	return errors.Join(lane.Close(), ticket.Close())
}
