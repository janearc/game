package main

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// calledAs is how game was called: the name it was run by, the words
// after it, the directory it ran in, and whose config and which home it
// reads.
type calledAs struct {
	name, dir, whose, home string
	args                   []string
}

// meant says on errs the run an unknown verb may have meant, naming game
// as it was called:
//
//	did you mean `game5 run sources-fetch`?
//
// it says nothing when game did not refuse the words as usage, when the
// word is a verb, or when no run matches. the exit status is game's own.
func (called calledAs) meant(code int, errs io.Writer) {
	words := leading(called.args)
	if code != exitUsage || count.None(len(words)) ||
		isVerb(words[count.First]) {
		return
	}
	cfg, err := config.Load(called.whose, called.home, called.dir)
	if err != nil {
		return
	}
	runs := matching(words, cfg.Runs())
	if count.None(len(runs)) {
		return
	}
	name := filepath.Base(called.name)
	said := make([]string, count.Nothing, len(runs))
	for _, run := range runs {
		said = append(said, "`"+name+" run "+run+"`")
	}
	fmt.Fprintf(errs, "did you mean %s?\n", strings.Join(said, " or "))
}

// leading is the words before the first flag or --: the unknown verb,
// and the words after it that may be the rest of a run's name.
func leading(args []string) []string {
	for at, arg := range args {
		if strings.HasPrefix(arg, "-") {
			return args[:at]
		}
	}
	return args
}

// isVerb is whether game declares a verb of that name.
func isVerb(word string) bool {
	return slices.ContainsFunc(pzmVerbs(), func(one pzmVerb) bool {
		return one.name == word
	})
}

// matching is the runs an unknown verb may have meant: the one named by
// the most leading words joined with dashes, as sources verify names
// sources-verify; or else every run whose name begins with the first
// word and a dash, as sources begins sources-fetch.
func matching(words []string, runs []config.Target) []string {
	names := make([]string, count.Nothing, len(runs))
	for _, run := range runs {
		names = append(names, run.Name())
	}
	for took := len(words); count.Positive(took); took-- {
		joined := strings.Join(words[:took], "-")
		if slices.Contains(names, joined) {
			return []string{joined}
		}
	}
	var out []string
	for _, name := range names {
		if strings.HasPrefix(name, words[count.First]+"-") {
			out = append(out, name)
		}
	}
	return out
}
