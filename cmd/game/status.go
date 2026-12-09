package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/repo"
)

// standing is where a package's tests stand against what is filed.
type standing int

// the standings, in the order the last line counts them.
const (
	current standing = iota
	stale
	untested
)

var standingNames = []string{"current", "stale", "never tested"}

// String is the standing as status says it.
func (state standing) String() string { return standingNames[state] }

// unseenWords follow the state of a package whose key holds a linked
// module outside the tree that has no version: an edit there moves no
// key, so the standing is not to be trusted.
const unseenWords = ", unseen module"

// mostMoved is how many moved inputs a stale package's line names
// before it says how many more.
const mostMoved = 3 // defined here: enough to say where to look

// the columns status says, after the package's: each one's width. the
// state's is the least: a line with unseenWords may need more.
const (
	stateWidth = len("never tested")
	lastWidth  = len("passed")
	coverWidth = len("100.0%")
	costWidth  = len("1234.5 s")
	rapidWidth = len("rapid")
)

// longCost is the seconds from which a cost is said without tenths.
const longCost = 10.0 // defined here: tenths matter under ten seconds

// statusLine is one package as status says it: its key, where it
// stands, the record it stands on, what moved since that record, and
// its mutation result as the column says it.
//
// a module that could not be keyed is a line of its own, with its
// directory as label and go's reason as unkeyed, and no key.
type statusLine struct {
	label    string
	unkeyed  string
	key      keys.Key
	state    standing
	last     evidence.Record
	moved    []keys.Input
	mutation string
}

// said is the line's state as status says it: the standing, and the
// words for a key that cannot see a module it links.
func (line statusLine) said() string {
	if line.unkeyed != "" {
		return cannotBeKeyed + line.unkeyed
	}
	if line.key.Unversioned() {
		return line.state.String() + unseenWords
	}
	return line.state.String()
}

// statusVerb is game status, asking the go on the path and saying the
// store's warnings on stderr.
func statusVerb(here repo.Repo, cfg config.Config, out io.Writer) error {
	return status(here, cfg, nil, out, os.Stderr)
}

// status says, for each package of each module that has tests, whether
// its result is current, stale or never tested, keyed as a plain game
// check runs the tests. it runs no test and writes nothing.
//
// a damaged record is said on errs and read past. a nested module's
// packages are named from the repository root.
func status(here repo.Repo, cfg config.Config, by runner,
	out, errs io.Writer) error {
	if !hasModules(here) {
		fmt.Fprintln(out, "status: no go.mod, so no go tests to say")
		return nil
	}
	found, err := modulesUnder(here.Dir(), nil)
	if err != nil {
		return err
	}
	made, failed, err := keyedSome(here.Dir(), found, cfg, by,
		count.Positive(cfg.CoverFloor()))
	if err != nil {
		return err
	}
	store, err := evidence.Open(here.Dir())
	if err != nil {
		return err
	}
	defer store.Close()
	lines, err := statusLines(store, made, errs)
	if err != nil {
		return err
	}
	lines = append(lines, unkeyedLines(failed)...)
	sayStatus(out, namerOf(here.Dir(), found), lines)
	return nil
}

// statusLines is where each key stands, in the order of the keys.
func statusLines(store *evidence.Store, made []keys.Key,
	errs io.Writer) ([]statusLine, error) {
	lines := make([]statusLine, count.Nothing, len(made))
	for _, key := range made {
		line, err := standingOf(store, key, errs)
		if err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// standingOf is where one key stands: filed, filed earlier under
// another key, or never, with its mutation result. warnings are said on
// errs and read past.
func standingOf(store *evidence.Store, key keys.Key,
	errs io.Writer) (statusLine, error) {
	line, err := standingOnly(store, key, errs)
	if err != nil {
		return line, err
	}
	line.mutation, err = mutationSaid(store, key, line.state, errs)
	return line, err
}

// standingOnly is where one key stands, before its mutation result.
func standingOnly(store *evidence.Store, key keys.Key,
	errs io.Writer) (statusLine, error) {
	line := statusLine{key: key, state: untested}
	rec, filed, err := store.Get(key.Package, key.Sum)
	if err := readPast(err, errs); err != nil {
		return line, err
	}
	if filed {
		line.state, line.last = current, rec
		return line, nil
	}
	rec, filed, err = store.Latest(key.Package)
	if err := readPast(err, errs); err != nil {
		return line, err
	}
	if filed {
		line.state, line.last = stale, rec
		line.moved = key.Moved(rec.Key)
	}
	return line, nil
}

// mutationSaid is the mutation column of a key that stands so: the result
// filed under it, or for a stale package the newest filed, "-" for none,
// and nothing for a package never tested with none under its key.
func mutationSaid(store *evidence.Store, key keys.Key, state standing,
	errs io.Writer) (string, error) {
	made, filed, err := store.GetMutation(key.Package, key.Sum)
	if err := readPast(err, errs); err != nil {
		return "", err
	}
	if !filed {
		said, err := soFarSaid(store, key, errs)
		if said != "" || err != nil {
			return said, err
		}
	}
	if !filed && state == stale {
		made, filed, err = store.LatestMutation(key.Package)
		if err := readPast(err, errs); err != nil {
			return "", err
		}
	}
	switch {
	case filed:
		return scoreSaid(made), nil
	case state == untested:
		return "", nil
	}
	return "-", nil
}

// soFarSaid is what the outcomes filed under a key say when no score is
// settled: how many were killed and how many survived. it is empty when
// none of either is filed.
func soFarSaid(store *evidence.Store, key keys.Key,
	errs io.Writer) (string, error) {
	filed, err := store.Outcomes(key.Package, key.Sum)
	if err := readPast(err, errs); err != nil {
		return "", err
	}
	var killed, survived int
	var unrun bool
	for _, made := range filed {
		switch {
		case made.Name == evidence.PackageName:
			unrun = true
		case made.State == "killed" || made.State == "timed out":
			killed++
		case made.State == "survived":
			survived++
		}
	}
	if count.None(killed+survived) && unrun {
		return "broken: the unchanged suite did not pass", nil
	}
	if count.None(killed + survived) {
		return "", nil
	}
	return fmt.Sprintf("%d killed, %d survived so far", killed,
		survived), nil
}

// scoreSaid is a mutation result as the column says it: a census's score,
// and a sample's with its interval.
func scoreSaid(made evidence.Mutation) string {
	if !made.Sampled {
		return fmt.Sprintf("%.1f%%", made.Score)
	}
	return fmt.Sprintf("%.1f%% (%.1f-%.1f)", made.Score, made.Low,
		made.High)
}

// readPast says the store's warnings on errs, one a line, and is nil
// for them; any other error is given back.
func readPast(err error, errs io.Writer) error {
	if !evidence.IsWarning(err) {
		return err
	}
	for _, said := range strings.Split(err.Error(), "\n") {
		fmt.Fprintf(errs, "status: %s\n", said)
	}
	return nil
}

// sayStatus says the lines in columns, the packages named by name, and
// then the count of each standing. the mutation column goes after rapid.
//
// a line whose key cannot see a module it links says so after its state,
// which widens that column for every line, and the last line counts them.
func sayStatus(out io.Writer, name packageNamer, lines []statusLine) {
	width, stateAt := len("PACKAGE"), stateWidth
	for _, line := range lines {
		width = max(width, len(line.named(name)))
		if line.unkeyed == "" {
			stateAt = max(stateAt, len(line.said()))
		}
	}
	sayRow(out, width, stateAt, "PACKAGE", "STATE", "LAST", "COVER",
		"COST", "RAPID", "MUTATION")
	tally := make([]int, len(standingNames))
	var cost float64
	var costless, unseen, unkeyed int
	for _, line := range lines {
		if line.unkeyed != "" {
			sayRow(out, width, stateAt, line.label, line.said())
			unkeyed++
			continue
		}
		tally[line.state]++
		if line.key.Unversioned() {
			unseen++
		}
		named := line.named(name)
		if line.state == untested {
			sayRow(out, width, stateAt, named, line.said(), "", "",
				"", rapidOf(line.key), line.mutation)
			continue
		}
		sayRow(out, width, stateAt, named, line.said(),
			verdict(line.last.Passed), percent(line.last.Coverage),
			seconds(line.last.Seconds), rapidOf(line.key),
			line.mutation)
		if line.state != stale {
			continue
		}
		fmt.Fprintf(out, "  moved: %s\n", movedSaid(line.moved))
		if line.last.Seconds < count.Nothing {
			costless++
			continue
		}
		cost += line.last.Seconds
	}
	said := tallySaid(tally, cost, costless)
	if count.Positive(unseen) {
		said += fmt.Sprintf("; %d with a linked module whose edits "+
			"are not seen, which check --stale always runs", unseen)
	}
	if count.Positive(unkeyed) {
		said += fmt.Sprintf("; %d modules that cannot be keyed", unkeyed)
	}
	fmt.Fprintln(out, said)
}

// sayRow says one row: the package padded to width, then the columns
// that are given, each padded to its own, the state's to stateAt, with
// no space at the end.
func sayRow(out io.Writer, width, stateAt int, name string,
	columns ...string) {
	widths := []int{-stateAt, -lastWidth, coverWidth, costWidth,
		-rapidWidth}
	row := fmt.Sprintf("%-*s", width, name)
	for at, column := range columns {
		if at < len(widths) {
			column = fmt.Sprintf("%*s", widths[at], column)
		}
		row += "  " + column
	}
	fmt.Fprintln(out, strings.TrimRight(row, " "))
}

// shortName is the package's path under the module, "." for the
// module's own, and the whole path for one outside it.
func shortName(module, pkg string) string {
	if pkg == module {
		return "."
	}
	if under, ok := strings.CutPrefix(pkg, module+"/"); ok {
		return under
	}
	return pkg
}

// verdict is a result as status says it.
func verdict(passed bool) string {
	if passed {
		return "passed"
	}
	return "failed"
}

// percent is a coverage as status says it, "-" when unknown.
func percent(coverage float64) string {
	if coverage < count.Nothing {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", coverage)
}

// seconds is a cost as status says it, "-" when unknown.
func seconds(cost float64) string {
	switch {
	case cost < count.Nothing:
		return "-"
	case cost < longCost:
		return fmt.Sprintf("%.1f s", cost)
	}
	return fmt.Sprintf("%.0f s", cost)
}

// rapidOf is "rapid" when the key has a Rapid input: the package's tests
// import rapid.
func rapidOf(key keys.Key) string {
	if slices.ContainsFunc(key.Inputs, func(in keys.Input) bool {
		return in.Kind == keys.Rapid
	}) {
		return "rapid"
	}
	return ""
}

// movedSaid is the moved inputs by kind and name: the first few, then
// how many more.
func movedSaid(moved []keys.Input) string {
	var names []string
	for _, in := range moved[:min(len(moved), mostMoved)] {
		names = append(names, in.String())
	}
	said := strings.Join(names, ", ")
	if more := len(moved) - mostMoved; count.Positive(more) {
		said += fmt.Sprintf(", and %d more", more)
	}
	return said
}

// tallySaid is the last line: how many stand each way, and what the
// stale cost to run where it is known.
func tallySaid(tally []int, cost float64, costless int) string {
	said := fmt.Sprintf("%d current, %d stale, %d never tested",
		tally[current], tally[stale], tally[untested])
	known := tally[stale] - costless
	switch {
	case count.None(tally[stale]):
		return said
	case count.None(known):
		return said + "; the stale cost is not known"
	}
	said += "; the stale about " + seconds(cost) + " to run"
	if count.Positive(costless) {
		said += fmt.Sprintf(" (%d not known)", costless)
	}
	return said
}
