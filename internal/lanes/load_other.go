//go:build !darwin

package lanes

import (
	"errors"

	"github.com/janearc/game/internal/count"
)

// Load is not read on this system. A run that would measure the machine
// for another lane is told so, and no other lane opens.
func (machine) Load() (float64, int, int, error) {
	return float64(count.Nothing), count.Nothing, count.Nothing, errNoLoad
}

// errNoLoad is why a machine's load is not read here.
var errNoLoad = errors.New("the lanes read a machine's load on macOS only")
