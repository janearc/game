package main

// the cover profile of game check: how much of a project its Go tests
// run, file by file. check runs the tests once, with a profile; this
// reads it, says the per-file report for --cover and turns it into
// go's html report for --html.
//
// Every file at 100% is what the bar asks; the floor is what fails.

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/count"
)

// covered is one file's lines, or statements for Go: how many could run,
// and how many the tests ran.
type covered struct {
	path       string
	count, ran int
	// missed is the first line of each Go block the tests never ran, in
	// order. only Go fills it.
	missed []int
}

// errNotFull is a report with a file below 100%.
var errNotFull = errors.New("cover: not every file is at 100%")

// errNothingCovered is a report with no file in it.
var errNothingCovered = errors.New("cover: no file of the project was measured")

// whole is the whole of a thing as a percentage, defined as a hundred.
const whole = 100

// percent is the file's share run, as a percentage; a file with nothing
// to run counts as all of it.
func (file covered) percent() float64 {
	if count.None(file.count) {
		return whole
	}
	return whole * float64(file.ran) / float64(file.count)
}

// short is whether some of the file was not run.
func (file covered) short() bool {
	return file.ran < file.count
}

// leastRunFirst orders files by run share, least first, then by path.
func leastRunFirst(one, other covered) int {
	if by := cmp.Compare(one.percent(), other.percent()); by != same {
		return by
	}
	return strings.Compare(one.path, other.path)
}

// same is what a comparison gives for equals, as cmp has defined it.
const same = 0

// report says each file's share on out, the least run first, then the
// total, and refuses a report with nothing in it or a file below 100%.
func report(files []covered, out io.Writer) error {
	if count.None(len(files)) {
		return errNothingCovered
	}
	slices.SortFunc(files, leastRunFirst)
	var all covered
	var short int
	for _, file := range files {
		fmt.Fprintf(out, "%6.1f%%  %s (%d of %d)\n", file.percent(),
			file.path, file.ran, file.count)
		all.count += file.count
		all.ran += file.ran
		if file.short() {
			short++
		}
	}
	fmt.Fprintf(out, "%6.1f%%  total (%d of %d)\n", all.percent(),
		all.ran, all.count)
	if count.Positive(short) {
		return fmt.Errorf("%w: %d below", errNotFull, short)
	}
	return nil
}

// goFolder is where check keeps its cover profiles and html report.
const goFolder = "bin/.cover"

// goProfile is where check keeps Go's merged cover profile.
const goProfile = goFolder + "/go.out"

// goHTML is where check --html keeps Go's html report.
const goHTML = goFolder + "/go.html"

// profileMode is the mode the merged profile is written with, defined by
// sys/stat.h's bits: the owner reads and writes, no one else does.
const profileMode = 0o600

// makeProfileFolder makes bin and the folder the cover profiles go in,
// without leaving dir.
//
// A checkout may hold bin or bin/.cover as a link out of the tree. game
// makes the folder, clears it and reads and writes the merged profile
// through an os.Root on dir, which refuses the link before the tests
// run. go writes the groups' profiles and the report by path, into what
// the root has cleared.
func makeProfileFolder(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	err = root.MkdirAll("bin", binMode)
	if err == nil {
		err = root.MkdirAll(goFolder, folderMode)
	}
	return errors.Join(err, root.Close())
}

// profileFiles reads each file's statements from the merged profile the
// tests in dir wrote.
func profileFiles(dir string) ([]covered, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	profile, err := root.ReadFile(goProfile)
	if err = errors.Join(err, root.Close()); err != nil {
		return nil, err
	}
	return goCovered(string(profile))
}

// mergeInto reads the profiles of the groups, relative to dir, and writes
// them merged to goProfile. a group that passed and wrote none is named,
// with the path it should have written.
func mergeInto(dir string, kept []testGroup) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	return errors.Join(mergeThrough(root, dir, kept), root.Close())
}

// mergeThrough is mergeInto on the root of dir.
func mergeThrough(root *os.Root, dir string, kept []testGroup) error {
	var profiles []string
	for _, each := range kept {
		profile, err := root.ReadFile(each.profile())
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("go test of the %s packages passed "+
				"but wrote no profile at %s: %w", each.name,
				filepath.Join(dir, each.profile()), err)
		}
		if err != nil {
			return err
		}
		profiles = append(profiles, string(profile))
	}
	merged, err := mergeProfiles(profiles)
	if err != nil {
		return err
	}
	return root.WriteFile(goProfile, []byte(merged), profileMode)
}

// mergeProfiles is the profiles as one: one mode line, then every block
// of each in turn. profiles of different modes are refused, since their
// counts do not add.
func mergeProfiles(profiles []string) (string, error) {
	var mode string
	var blocks strings.Builder
	for _, profile := range profiles {
		head, rest, _ := strings.Cut(profile, "\n")
		if !strings.HasPrefix(head, "mode:") {
			return "", fmt.Errorf("%w: no mode line: %q",
				errProfile, head)
		}
		if mode != "" && head != mode {
			return "", fmt.Errorf("%w: modes differ: %q and %q",
				errProfile, mode, head)
		}
		mode = head
		blocks.WriteString(rest)
		if rest != "" && !strings.HasSuffix(rest, "\n") {
			blocks.WriteString("\n")
		}
	}
	return mode + "\n" + blocks.String(), nil
}

// coverGoHTML turns the merged profile into go's html report and says
// where it is.
func coverGoHTML(dir string, by runner, out io.Writer) error {
	if _, err := by(dir, "go", "tool", "cover", "-html="+goProfile,
		"-o", goHTML); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "cover: html report at %s\n",
		filepath.Join(dir, goHTML))
	return err
}

// startLine is the line a profile's span begins on, from "12.3,14.2", and
// nothing for a span it cannot read.
func startLine(span string) int {
	line, _, _ := strings.Cut(span, ".")
	number, _ := strconv.Atoi(line)
	return number
}

// errProfile is a cover profile line game cannot read.
var errProfile = errors.New("cover: a profile line it cannot read")

// profileFields is what a profile line holds after the file: the span,
// the statement count and the run count, defined by go's profile format.
const profileFields = 3

// goCovered is a Go cover profile's statements, file by file. A block
// listed twice counts once, run if either says so.
func goCovered(profile string) ([]covered, error) {
	type block struct{ count, ran, line int }
	blocks := map[string]map[string]block{}
	for _, line := range strings.Split(profile, "\n") {
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		var span string
		var counted, runs int
		file, rest, found := strings.Cut(line, ":")
		if !found {
			return nil, fmt.Errorf("%w: %q", errProfile, line)
		}
		read, err := fmt.Sscanf(rest, "%s %d %d", &span, &counted,
			&runs)
		if err != nil || read != profileFields {
			return nil, fmt.Errorf("%w: %q", errProfile, line)
		}
		if blocks[file] == nil {
			blocks[file] = map[string]block{}
		}
		seen := blocks[file][span]
		seen.count = counted
		seen.line = startLine(span)
		if count.Positive(runs) {
			seen.ran = counted
		}
		blocks[file][span] = seen
	}
	files := make([]covered, count.Nothing, len(blocks))
	for file, spans := range blocks {
		summed := covered{path: file}
		for _, each := range spans {
			summed.count += each.count
			summed.ran += each.ran
			if count.Positive(each.count) && count.None(each.ran) {
				summed.missed = append(summed.missed, each.line)
			}
		}
		slices.Sort(summed.missed)
		summed.missed = slices.Compact(summed.missed)
		files = append(files, summed)
	}
	return files, nil
}

// clearProfiles removes the profile of each group, the merged one and
// the html report from dir, so a profile read after the tests is one
// they wrote and go writes the report into a name that is no link. a
// file that is not there is fine.
func clearProfiles(dir string, groups []testGroup) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	names := []string{goProfile, goHTML}
	for _, each := range groups {
		names = append(names, each.profile())
	}
	for _, name := range names {
		err = root.Remove(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.Join(err, root.Close())
		}
	}
	return root.Close()
}
