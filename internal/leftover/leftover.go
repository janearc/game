// Package leftover removes the files a step staged before it failed, and
// says when it cannot, so the error a caller returns names what stayed
// on disk.
package leftover

import (
	"errors"
	"os"
)

// Remove is the failure to remove the file at path, or nil. A file that
// is already gone is no failure. A caller joins it to the error it is
// returning, as errors.Join(cause, leftover.Remove(path)), so a staged
// file that stayed is in the error and not found later.
func Remove(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
