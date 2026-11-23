package reach

import (
	"fmt"
	"slices"
	"strings"

	"github.com/janearc/game/internal/count"
)

// modeLine begins the first line of a cover profile.
const modeLine = "mode: "

// block is one block of a cover profile: its file under the module,
// where it starts, and whether it ran.
type block struct {
	file    string
	at      place
	covered bool
}

// blocks reads a cover profile, one line a block after its mode line:
// file:line.col,line.col statements count. a block of a file outside
// the module is passed over.
func blocks(profile, module string) ([]block, error) {
	lines := strings.Split(strings.TrimSpace(profile), "\n")
	if !strings.HasPrefix(lines[count.First], modeLine) {
		return nil, fmt.Errorf("not a cover profile: %q",
			lines[count.First])
	}
	var got []block
	for _, line := range lines[count.One:] {
		one, inside, err := blockOf(line, module)
		if err != nil {
			return nil, err
		}
		if inside {
			got = append(got, one)
		}
	}
	return got, nil
}

// blockOf reads one line of a profile, and whether its file is in the
// module.
func blockOf(line, module string) (block, bool, error) {
	at := strings.LastIndex(line, ":")
	if at < count.Nothing {
		return block{}, false, fmt.Errorf("not a block: %q", line)
	}
	var from, to place
	var statements, ran int
	_, err := fmt.Sscanf(line[count.Next(at):], "%d.%d,%d.%d %d %d",
		&from.line, &from.col, &to.line, &to.col, &statements, &ran)
	if err != nil {
		return block{}, false, fmt.Errorf("not a block: %q: %w", line,
			err)
	}
	file, inside := strings.CutPrefix(line[:at], module+"/")
	return block{file, from, count.Positive(ran)}, inside, nil
}

// functionsOf is what blocks say of the functions: those with a block
// that ran, and those with any block. known is false when a block ran
// in a file the index does not have: then what ran is not known.
func functionsOf(found []block, where index) (ran, measured []string,
	known bool) {
	known = true
	for _, one := range found {
		spans, read := where[one.file]
		if !read {
			known = known && !one.covered
			continue
		}
		at := slices.IndexFunc(spans, func(fn span) bool {
			return fn.from.before(one.at) && one.at.before(fn.to)
		})
		if at < count.Nothing {
			continue
		}
		name := one.file + ":" + spans[at].name
		measured = append(measured, name)
		if one.covered {
			ran = append(ran, name)
		}
	}
	return sortedSet(ran), sortedSet(measured), known
}

// sortedSet is the words sorted, each once.
func sortedSet(words []string) []string {
	slices.Sort(words)
	return slices.Compact(words)
}
