package main

import (
	"fmt"
	"os"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lint"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// lintVerb is game lint. it lists every finding unless --count, tallying
// on the call's output, and saying on standard error that there are no
// rules. with --since REV it lints only what changed between REV and
// HEAD, as lint.RunSince says. lint.Verdict decides the exit code.
func lintVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	out, tallies := call.Out(), call.On("count")
	rules, err := lint.Describe(cfg.Lint())
	if err != nil {
		return err
	}
	if rules.Empty() {
		fmt.Fprintln(os.Stderr,
			"lint: hey buddy, i live to lint. where is "+
				"that config? add lint lines to "+
				"~/.config/game/config or .game",
		)
		return nil
	}
	found, err := lintFound(rules, here, call, cfg.Scope())
	if err != nil {
		return err
	}
	looks := map[string]int{}
	for _, finding := range found {
		if finding.Look() {
			looks[finding.Rule()]++
		}
		if !tallies {
			fmt.Fprintln(out, finding)
		}
	}
	for rule, many := range looks {
		fmt.Fprintf(out, "look: %d %s\n", many, rule)
	}
	// lint.Verdict decides the exit code. it is its own function so a
	// test can call it.
	if _, _, err := lint.Verdict(found); err != nil {
		return err
	}
	fmt.Fprintln(out, "lint: clean")
	return nil
}

// lintFound is what the rules find: in the whole tree, or with --since
// in the files changed between that revision and HEAD. Run from a
// directory below the root, only the findings in that directory.
func lintFound(
	rules lint.Lint, here repo.Repo, call pzm.Call, scope string,
) ([]lint.Finding, error) {
	found, err := lintRan(rules, here, call)
	return lint.InScope(found, scope), err
}

// lintRan is lintFound before the scope is applied.
func lintRan(
	rules lint.Lint, here repo.Repo, call pzm.Call,
) ([]lint.Finding, error) {
	if call.Given("since") {
		return rules.RunSince(here, call.Value("since"))
	}
	return rules.Run(here)
}
