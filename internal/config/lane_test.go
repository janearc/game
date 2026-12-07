package config_test

import (
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// what the lane tests say, defined here: the most the docs show, the
// lines the first test says, and one past the longest name.
const (
	laneMostShown = 2  // defined here: the most the docs show
	linesSaid     = 2  // defined here: the lines the first test says
	nameTooLong   = 33 // defined here: one past the longest name, 32
	longestName   = 32 // defined here: the longest name a lane may have
)

// the dotfile's lane lines are read in the order said, each with the
// most it says, or none.
func TestLaneLinesAreRead(t *testing.T) {
	cfg, err := parsed("lane operator 2\nlane night-1\n", true)
	if err != nil {
		t.Fatal(err)
	}
	said := cfg.Lanes()
	if len(said) != linesSaid ||
		said[count.First].Name() != "operator" ||
		said[count.First].Most() != laneMostShown ||
		said[count.One].Name() != "night-1" ||
		said[count.One].Most() != count.Nothing {
		t.Fatalf("lane lines read as %+v", said)
	}
}

// the names a lane may and may not have. azazel holds a request's lane
// to the same shape, and its tests use this same table:
// azazel/internal/queue/any_lane_test.go in slayer. Change both at once.
var (
	goodLaneNames = []string{
		"operator", "night-2", "gpu", "render", "a",
		"2d", "a-", strings.Repeat("a", longestName),
	}
	badLaneNames = []string{
		"", "Operator", "Opera_tor", "opera/tor",
		"-operator", "por ter", "../gpu", "pörter", "por.ter",
		strings.Repeat("a", nameTooLong),
	}
)

// a name that is not lowercase letters, digits and hyphens, or starts
// with a hyphen, or is too long, and a most that is no whole number of
// at least one, are refused by line, saying what a lane line wants.
func TestAntiLaneBadNameIsRefused(t *testing.T) {
	for _, bad := range []string{
		"lane Capitalized", "lane under_scored", "lane path/name", "lane -args",
		"lane " + strings.Repeat("a", nameTooLong), "lane operator 0",
		"lane operator two", "lane operator 02",
	} {
		_, err := parsed(bad+"\n", true)
		if err == nil || !strings.Contains(err.Error(),
			"the.file:1: lane: lane wants a name of up to 32") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// every name of the shared table is a lane's name or not, as it says.
func TestLaneNamesHoldToTheSharedTable(t *testing.T) {
	for _, name := range goodLaneNames {
		if !config.LaneNamed(name) {
			t.Errorf("%q refused", name)
		}
	}
	for _, name := range badLaneNames {
		if config.LaneNamed(name) {
			t.Errorf("%q taken", name)
		}
	}
}

// a most above the most any queue opens is refused by line, saying it.
func TestAntiLaneMostAboveTheCeilingIsRefused(t *testing.T) {
	_, err := parsed("lane operator 4\n", true)
	if err == nil || !strings.Contains(err.Error(), "the.file:1: lane: "+
		"lane operator asks for 4 lanes, and a queue opens 3 at most") {
		t.Fatalf("a most of four: %v", err)
	}
	if _, err := parsed("lane operator 3\n", true); err != nil {
		t.Fatalf("a most of three: %v", err)
	}
}

// a repository's .game may not say a lane: the lanes are the machine's.
func TestAntiLaneInAGameFileIsRefused(t *testing.T) {
	_, err := parsed("lane operator 2\n", false)
	if err == nil || !strings.Contains(err.Error(),
		"lanes are the machine's") {
		t.Fatalf("a .game's lane line: %v", err)
	}
}

// a lane is said once.
func TestAntiLaneSaidTwiceIsRefused(t *testing.T) {
	_, err := parsed("lane operator 2\nlane operator 1\n", true)
	if err == nil || !strings.Contains(err.Error(),
		"the.file:2: lane: lane operator is said twice") {
		t.Fatalf("a lane said twice: %v", err)
	}
}
