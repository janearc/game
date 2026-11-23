package main

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
)

// conflict is one text hunk; offsets refer to the complete worktree snapshot.
type conflict struct {
	start, end         int
	ours, base, theirs []byte
}

// conflicts recognizes Git's standard text and diff3 markers. Ambiguous,
// nested, incomplete, and custom-sized markers are refused rather than guessed.
func conflicts(body []byte) ([]conflict, error) {
	if bytes.IndexByte(body, 0) >= 0 {
		return nil, fmt.Errorf("binary file; resolve it separately")
	}
	lines := bytes.SplitAfter(body, []byte("\n"))
	if hasCustomMarkers(lines) {
		return nil, fmt.Errorf("custom-sized conflict markers; " +
			"resolve this file separately")
	}
	var found []conflict
	offset, state, start := 0, 0, 0
	var ours, baseText, theirs []byte
	for _, raw := range lines {
		line := strings.TrimSuffix(string(raw), "\n")
		line = strings.TrimSuffix(line, "\r")
		open := strings.HasPrefix(line, "<<<<<<< ") || line == "<<<<<<<"
		base := strings.HasPrefix(line, "||||||| ") || line == "|||||||"
		sep := line == "======="
		end := strings.HasPrefix(line, ">>>>>>> ") || line == ">>>>>>>"
		marker := open || base || sep || end
		switch state {
		case 0:
			if open {
				start, state = offset, 1
				ours, baseText, theirs = nil, nil, nil
			} else if marker {
				return nil, fmt.Errorf("unexpected conflict " +
					"marker; resolve this file separately")
			}
		case 1:
			if base {
				state = 2
			} else if sep {
				state = 3
			} else if marker {
				return nil, fmt.Errorf("nested conflict " +
					"marker; resolve this file separately")
			} else {
				ours = append(ours, raw...)
			}
		case 2:
			if sep {
				state = 3
			} else if marker {
				return nil, fmt.Errorf("ambiguous base " +
					"marker; resolve this file separately")
			} else {
				baseText = append(baseText, raw...)
			}
		case 3:
			if end {
				found = append(found, conflict{
					start: start, end: offset + len(raw),
					ours: ours, base: baseText,
					theirs: theirs,
				})
				state = 0
			} else if marker {
				return nil, fmt.Errorf("nested conflict " +
					"marker; resolve this file separately")
			} else {
				theirs = append(theirs, raw...)
			}
		}
		offset += len(raw)
	}
	if state != 0 {
		return nil, fmt.Errorf("incomplete conflict marker; " +
			"resolve this file separately")
	}
	return found, nil
}

// hasCustomMarkers recognizes a complete nonstandard marker sequence.
// Individual < or > lines are ordinary Markdown and shell syntax.
func hasCustomMarkers(lines [][]byte) bool {
	states := map[int]byte{}
	for _, raw := range lines {
		line := strings.TrimSuffix(string(raw), "\n")
		line = strings.TrimSuffix(line, "\r")
		if line == "" || !strings.ContainsRune("<=>", rune(line[0])) {
			continue
		}
		size := 0
		for size < len(line) && line[size] == line[0] {
			size++
		}
		if size == 7 || (size < len(line) && line[size] != ' ' &&
			line[size] != '\t') {
			continue
		}
		switch line[0] {
		case '<':
			states[size] = 1
		case '=':
			if size == len(line) && states[size] == 1 {
				states[size] = 2
			}
		case '>':
			if states[size] == 2 {
				return true
			}
		}
	}
	return false
}

// takeConflict replaces one hunk with the chosen side.
func takeConflict(body []byte, h conflict, incoming bool) []byte {
	chosen := h.ours
	if incoming {
		chosen = h.theirs
	}
	out := make([]byte, 0, len(body)-(h.end-h.start)+len(chosen))
	out = append(out, body[:h.start]...)
	out = append(out, chosen...)
	return append(out, body[h.end:]...)
}

// safeLine renders control characters harmlessly; source bytes are unchanged.
func safeLine(line string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '�'
		}
		return r
	}, line)
}
