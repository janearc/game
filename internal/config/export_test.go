package config

import (
	"slices"

	pzm "github.com/janearc/puzzlemouth/config"
)

// Settings are the keys a file may say, in the order they are declared,
// with the words each takes and its help. The tests that list keys ask
// the declaration, and the program never does.
func Settings() []pzm.Setting { return schema.Settings() }

// LaneNamed is whether a name may be a lane's, as a lane line is held to.
func LaneNamed(name string) bool { return laneNamed(name) }

// FoldGame5 reads a repository's .game5 into cfg as Load does, so a test
// can give it a repository Load would refuse before reaching it.
func FoldGame5(cfg *Config, repo, home string) error {
	return cfg.foldGame5(repo, home)
}

// Compares is whether a field of Config is compared by Differences or
// named as one it leaves out.
func Compares(field string) bool {
	for _, one := range compared {
		if one.field == field {
			return true
		}
	}
	return slices.Contains(notCompared, field)
}

// FromSource is a conversion as if it were made from this .game text.
func FromSource(source string) Conversion { return Conversion{source: source} }

// FirstWord is the line's first word and the rest, as the reader cuts it.
func FirstWord(said string) (string, string) { return firstWord(said) }
