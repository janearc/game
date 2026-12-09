package main

import (
	"fmt"
	"io"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/modules"
)

// staleEach is the lister of check --stale over a repository of nested
// modules: onlyStale's listing, asked once in each module's directory as
// the run lists them, found in order.
//
// what every module leaves out is kept together, and said once, named
// from the repository root, when the last module is listed; so is a run
// of nothing at all.
func (pending *filing) staleEach(found []modules.Module, out,
	errs io.Writer) lister {
	left, running := len(found), false
	return func(dir string, rapid bool, by runner) ([]string, []string,
		error) {
		left--
		got, err := pending.staleListed(dir, rapid, by, errs)
		pending.skipped = append(pending.skipped, got.skipped...)
		running = running || err != nil || got.whole ||
			count.Positive(len(got.plain)+len(got.withRapid))
		if count.None(left) {
			sayNamedSkipped(out, namedIn(found), pending.skipped)
			if !running {
				fmt.Fprint(out, nothingRun)
			}
		}
		return got.plain, got.withRapid, err
	}
}
