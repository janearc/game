package config

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/count"
)

// versionParts is how many numbers a version has: major, minor, patch.
const versionParts = 3 // defined by semantic versioning: three numbers

// where each number sits in a version's parts.
const (
	majorAt = count.First
	minorAt = count.One
	patchAt = versionParts - count.One
)

// Version is a release of game: three whole numbers, `MAJOR.MINOR.PATCH`.
type Version struct{ major, minor, patch int }

// ParseVersion reads `MAJOR.MINOR.PATCH`, with one leading v allowed. each
// number is plain digits with no leading zero, and nothing else follows.
func ParseVersion(text string) (Version, bool) {
	parts := strings.Split(strings.TrimPrefix(text, "v"), ".")
	if len(parts) != versionParts {
		return Version{}, false
	}
	var numbers [versionParts]int
	for at, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < count.Nothing ||
			part != strconv.Itoa(number) {
			return Version{}, false
		}
		numbers[at] = number
	}
	return Version{numbers[majorAt], numbers[minorAt],
		numbers[patchAt]}, true
}

// Before is whether this version is older than the other: the first of
// major, minor and patch that differs decides.
func (one Version) Before(other Version) bool {
	order := cmp.Or(cmp.Compare(one.major, other.major),
		cmp.Compare(one.minor, other.minor),
		cmp.Compare(one.patch, other.patch))
	return order < count.Nothing
}

// String is the version as `MAJOR.MINOR.PATCH`, with no v.
func (one Version) String() string {
	return fmt.Sprintf("%d.%d.%d", one.major, one.minor, one.patch)
}
