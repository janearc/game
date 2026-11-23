package repo

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// BlobBatch reads the named full object IDs with one Git process, in order.
// Bodies are returned byte-for-byte. IDs must be full SHA-1 or SHA-256 IDs.
func (here Repo) BlobBatch(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var input strings.Builder
	for _, id := range ids {
		if (len(id) != 40 && len(id) != 64) || strings.ToLower(id) != id {
			return nil, fmt.Errorf("invalid blob object ID %q", id)
		}
		if _, err := hex.DecodeString(id); err != nil {
			return nil, fmt.Errorf("invalid blob object ID %q", id)
		}
		input.WriteString(id + "\n")
	}
	out, err := here.output(input.String(), nil, []string{"cat-file", "--batch"})
	if err != nil {
		return nil, err
	}
	bodies := make([]string, 0, len(ids))
	for _, id := range ids {
		header, _, _ := strings.Cut(out, "\n")
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[0] != id || fields[1] != "blob" {
			return nil, fmt.Errorf("git cat-file: unexpected answer for %s", id)
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 {
			return nil, fmt.Errorf("git cat-file: invalid size for %s", id)
		}
		body, rest, err := answer(out, id)
		if err != nil {
			return nil, err
		}
		bodies = append(bodies, body)
		out = rest
	}
	if out != "" {
		return nil, fmt.Errorf("git cat-file: unexpected extra data")
	}
	return bodies, nil
}
