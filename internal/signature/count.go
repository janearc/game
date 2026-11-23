package signature

import (
	"bytes"

	"github.com/janearc/game/internal/count"
)

// sniff is how much of a file is looked at for a NUL byte, as git has
// defined it: 8000 bytes.
const sniff = 8000

// Lines is the lines of a file's bytes, and whether the file is binary.
// a binary file, one with a NUL byte in its first 8000 bytes, has no
// lines. a last line with no newline counts.
func Lines(body []byte) (lines int, binary bool) {
	head := body[:min(len(body), sniff)]
	if bytes.IndexByte(head, 0) >= count.Nothing {
		return count.Nothing, true
	}
	lines = bytes.Count(body, []byte{'\n'})
	if count.Positive(len(body)) && body[count.Last(len(body))] != '\n' {
		lines = count.Next(lines)
	}
	return lines, false
}
