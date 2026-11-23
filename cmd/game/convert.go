package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// aboutConvert is what convert does, for the refusal of a word it does
// not take.
const aboutConvert = "writes .game5/ from .game; --dry-run says what " +
	"it would write"

// convertVerb is game convert: a .game5 written from the .game, then both
// read and compared. it writes only under .game5/ and leaves .game.
func convertVerb(here repo.Repo, _ config.Config, call pzm.Call) error {
	if count.Positive(len(call.Args())) {
		return fmt.Errorf("convert takes no words: it %s", aboutConvert)
	}
	out := call.Out()
	done, err := config.Convert(here.Dir())
	if errors.Is(err, config.ErrConverted) {
		return errors.New("convert: " + config.Game5 + " is already " +
			"here, so nothing was written. remove it to convert " +
			"again, or compare it with .game by hand")
	}
	if err != nil {
		return fmt.Errorf("convert: %w", err)
	}
	tell(out, done, call.DryRun())
	if call.DryRun() {
		fmt.Fprintln(out, "dry run: nothing was written")
		return nil
	}
	if err := done.Write(here.Dir()); err != nil {
		return fmt.Errorf("convert: %w", err)
	}
	return compareConverted(done, here.Dir(), out)
}

// tell says each file of the conversion, and the game line it drops.
func tell(out io.Writer, done config.Conversion, dry bool) {
	verb := "wrote"
	if dry {
		verb = "would write"
	}
	for _, made := range done.Files {
		fmt.Fprintf(out, "%s %s (%d)\n", verb, made.Path, made.Settings)
	}
	if done.Dropped != "" {
		fmt.Fprintf(out, "the game line, game %s, is not written: "+
			"%s being there says the repository is game5's\n",
			done.Dropped, config.Game5)
	}
}

// compareConverted reads .game and .game5 each on its own and says
// whether they give the same configuration, and what differs if not.
func compareConverted(done config.Conversion, dir string,
	out io.Writer) error {
	differs := done.Verify(dir)
	if count.None(len(differs)) {
		fmt.Fprintln(out, ".game and .game5 give the same "+
			"configuration. when you are satisfied, remove .game "+
			"yourself; game does not")
		return nil
	}
	for _, line := range differs {
		fmt.Fprintln(out, "differs: "+line)
	}
	return errors.New("convert: " + strings.Join([]string{
		".game and .game5 do not give the same configuration;",
		"what was written is left for you to look at",
	}, " "))
}
