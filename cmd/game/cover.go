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
	"strings"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/coverprofile"
	"github.com/janearc/game/internal/modules"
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
// through an os.Root on dir, which refuses the link before the tests run.
//
// go writes the groups' profiles and the report by path, into what the
// root has cleared.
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
	defer root.Close()
	profile, err := root.Open(goProfile)
	if err != nil {
		return nil, err
	}
	files, err := readCoverage(profile)
	return files, errors.Join(err, profile.Close())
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
				"but wrote no profile at %s: %w", each.label(),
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
// where it is. go finds each file of the profile through the module of
// the directory it runs in, so a repository with nested modules has a
// report for each module, made from its own share of the profile.
func coverGoHTML(dir string, by runner, out io.Writer) error {
	found, err := modulesUnder(dir, nil)
	if err != nil {
		return err
	}
	if count.Positive(len(nestedOf(found))) {
		return coverModulesHTML(dir, found, by, out)
	}
	if _, err := by(dir, "go", "tool", "cover", "-html="+goProfile,
		"-o", goHTML); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "cover: html report at %s\n",
		filepath.Join(dir, goHTML))
	return err
}

// errProfile is a Go cover profile that cannot be read.
var errProfile = errors.New("cover: invalid Go cover profile")

// readCoverage is each file's statements, and those run, in a profile.
func readCoverage(input io.Reader) ([]covered, error) {
	profiles, err := coverprofile.Read(input)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errProfile, err)
	}
	var files []covered
	for _, p := range profiles {
		f := covered{path: p.FileName}
		for _, block := range p.Blocks {
			f.count += block.NumStmt
			if block.Count > 0 {
				f.ran += block.NumStmt
			} else if block.NumStmt > 0 {
				f.missed = append(f.missed, block.StartLine)
			}
		}
		f.missed = slices.Compact(f.missed)
		files = append(files, f)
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
		if each.nested() {
			names = append(names, modulePart(modules.Root),
				modulePart(each.module), htmlReport(each.module))
		}
	}
	for _, name := range names {
		err = root.Remove(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.Join(err, root.Close())
		}
	}
	return root.Close()
}
