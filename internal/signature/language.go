// Package signature counts the lines of a repository's tracked files,
// by directory and by language, and says where its tests are thin.
// doc/game5-signature.md says what it counts and how. nothing in it
// prints, reads a clock or writes outside the repository it is given.
package signature

import (
	"path"
	"strings"
)

// Language is what a file is, by its ending.
type Language int

// the languages, in the order a table says them.
const (
	Go Language = iota
	GoTest
	Markdown
	Shell
	C
	YAML
	TOML
	JSON
	Game
	Other
	// Languages is how many there are.
	Languages
)

var languageNames = [Languages]string{
	"go", "go test", "markdown", "shell", "c", "yaml", "toml", "json",
	"game", "other",
}

// String is the language as a table says it.
func (lang Language) String() string { return languageNames[lang] }

// endings is the language of each ending that is not _test.go.
var endings = map[string]Language{
	".go": Go, ".md": Markdown, ".sh": Shell, ".bash": Shell,
	".zsh": Shell, ".c": C, ".h": C, ".yaml": YAML, ".yml": YAML,
	".toml": TOML, ".json": JSON, ".game": Game,
}

// testEnding is what makes a go file a go test.
const testEnding = "_test.go"

// Of is the language of a file by its path. a file named .game is the
// game language, as is one that ends .game.
func Of(file string) Language {
	base := path.Base(file)
	if strings.HasSuffix(base, testEnding) {
		return GoTest
	}
	if lang, ok := endings[path.Ext(base)]; ok {
		return lang
	}
	return Other
}
