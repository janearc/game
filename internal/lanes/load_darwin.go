package lanes

import (
	"bytes"
	"encoding/binary"
	"errors"
	"runtime"

	"golang.org/x/sys/unix"

	"github.com/janearc/game/internal/count"
)

// Load reads the machine's load average and free memory from the kernel,
// as uptime and memory_pressure do.
func (machine) Load() (float64, int, int, error) {
	raw, rawErr := unix.SysctlRaw("vm.loadavg")
	var averages loadavg
	readErr := binary.Read(bytes.NewReader(raw), binary.NativeEndian,
		&averages)
	free, freeErr := unix.SysctlUint32("kern.memorystatus_level")
	err := errors.Join(rawErr, readErr, freeErr)
	return averages.lastMinute(), runtime.NumCPU(), int(free), err
}

// loadavg is the kernel's struct loadavg as words, as sys/resource.h
// lays it out on a 64-bit machine: three load averages in fixed point,
// a word of padding, and the scale they are kept in, a long of two
// words, the low one first.
//
// The scale is `FSCALE`, 2048 on darwin, so its high word is nothing and
// the low word is the scale.
type loadavg [loadavgWords]uint32

// the words of struct loadavg, defined by sys/resource.h.
const (
	loadavgWords = 6 // defined by sys/resource.h: averages, pad, scale
	scaleLow     = 4 // defined by sys/resource.h: the scale's low word
)

// lastMinute is the load average over the last minute. A struct that
// could not be read gives no number, and its error says so.
func (averages loadavg) lastMinute() float64 {
	scale := float64(averages[scaleLow])
	return float64(averages[count.First]) / scale
}
