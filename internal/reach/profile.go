package reach

import (
	"slices"
	"strings"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/coverprofile"
)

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
	profiles, err := coverprofile.Read(strings.NewReader(profile))
	if err != nil {
		return nil, err
	}
	var got []block
	for _, p := range profiles {
		file, inside := strings.CutPrefix(p.FileName, module+"/")
		if !inside {
			continue
		}
		for _, b := range p.Blocks {
			start := place{b.StartLine, b.StartCol}
			got = append(got, block{file, start, b.Count > 0})
		}
	}
	return got, nil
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
