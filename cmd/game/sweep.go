package main

import (
	"fmt"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sweep"
	"github.com/janearc/puzzlemouth/pzm"
)

// sweepVerb is game sweep [REV]: the tree at HEAD or REV, for the fixed
// patterns, the never-words and the author, never the history, since a
// release is one flat commit. with --since REV only the files added or
// modified between REV and the swept revision are read.
//
// with no never-words it never reports clean. each hit is said on the
// call's output.
func sweepVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	args, out, never := call.Args(), call.Out(), neverWords()
	rev := "HEAD"
	if asked, _, said := verbWord(args); said {
		rev = asked
	}
	if strings.HasPrefix(rev, "-") {
		return fmt.Errorf("sweep: %q begins with a hyphen, so git "+
			"would read it as an option, not a revision; "+
			"game sweep --help says what sweep takes", rev)
	}
	hits, err := sweepHits(here, cfg, call, rev, never)
	if err != nil {
		return err
	}
	for _, hit := range hits {
		fmt.Fprintf(out, "sweep: %s\n", hit)
	}
	switch {
	case count.Positive(len(hits)):
		return fmt.Errorf("%d hit(s)", len(hits))
	case never.Empty():
		return fmt.Errorf("%s has none of the fixed "+
			"patterns, but this game was built without "+
			"never-words, so none were looked for", rev)
	}
	fmt.Fprintf(out, "sweep: %s is clean\n", rev)
	return nil
}

// sweepHits is what the sweep finds at rev: in the whole tree, or with
// --since in the files added or modified between that revision and rev.
// the patterns and the exceptions are the same either way.
func sweepHits(
	here repo.Repo,
	cfg config.Config,
	call pzm.Call,
	rev string,
	never sweep.Never,
) ([]sweep.Hit, error) {
	if !call.Given("since") {
		return sweep.TreeAndExcept(here, rev, never, cfg.Author(),
			cfg.SweepAllow(), nil, cfg.ExcludeExact(), cfg.Exclude()...)
	}
	since := call.Value("since")
	named, err := here.Changed(since, rev)
	if err != nil {
		return nil, fmt.Errorf("sweep: --since: %w", err)
	}
	return sweep.TreeNamed(here, rev, named, never, cfg.Author(),
		cfg.SweepAllow(), cfg.ExcludeExact(), cfg.Exclude()...)
}

// what the pairing verbs do, said when one is given a word.
const (
	aboutStick = "claims this repository: a committed .sticky with your " +
		"name, pushed to the road. refused on main, or when someone " +
		"else holds it."
	aboutSticky = "follows the claim: fast-forwards this branch to the " +
		"holder's commit, now and on every build. refused over " +
		"anything divergent."
	aboutUnstick = "lets go of the claim: removes .sticky, commits, pushes."
)

// noWords reads the words after a verb that takes none. any word is an
// error that says what the verb does.
func noWords(name, about string, args []string) error {
	if word, _, said := verbWord(args); said {
		return fmt.Errorf(
			"%s takes no words, and %q is one. game %s: %s",
			name,
			word,
			name,
			about,
		)
	}
	return nil
}
