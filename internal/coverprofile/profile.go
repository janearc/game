// Package coverprofile reads Go test profiles used for coverage and reach.
package coverprofile

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"

	"golang.org/x/tools/cover"
)

// Read accepts Go's three coverage modes and merges duplicate blocks.
func Read(input io.Reader) ([]*cover.Profile, error) {
	r := bufio.NewReader(input)
	line, err := r.ReadSlice('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	switch string(bytes.TrimRight(line, "\r\n")) {
	case "mode: set", "mode: count", "mode: atomic":
	default:
		return nil, fmt.Errorf("invalid Go coverage mode %q", line)
	}
	return cover.ParseProfilesFromReader(io.MultiReader(bytes.NewReader(line), r))
}
