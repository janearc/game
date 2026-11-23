package config_test

import (
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// drawnSetting is one setting of a drawn .game, in any of the keys that
// have a folder, with names drawn from few so that a key repeats them.
func drawnSetting(t *rapid.T, at int) string {
	name := rapid.SampledFrom([]string{"a", "b", "c", "mocks"}).
		Draw(t, "name")
	word := plainWord.Draw(t, "word")
	member := strconv.Itoa(at)
	forms := []string{
		"omit " + word, "exclude " + word, "lint words " + word,
		"lint allow " + word + ".md width", "lint width 80",
		"lint tab 2", "needs N" + member + " for " + word,
		"stack m" + member + " main", "gpu ./" + word,
		"target " + name + " . :: go build " + word,
		"run " + name + " . :: go run " + word,
		"cover allow " + word + ".go why not",
		"sweep allow " + word + ".md emails",
		"omit $" + "TOOLS/" + word,
	}
	return rapid.SampledFrom(forms).Draw(t, "setting")
}

// drawnGame is a .game drawn: settings of every kind in any order, and
// comments and blank lines between them. it returns the text and how
// many comment lines it holds.
func drawnGame(t *rapid.T, most int) (string, int) {
	lines := []string{"# a header"}
	comments := count.One
	if rapid.Bool().Draw(t, "names it") {
		lines = append(lines, "name "+plainWord.Draw(t, "name"))
	}
	lines = append(lines, "var TOOLS ~/tools")
	for at := range rapid.IntRange(count.Nothing, most).Draw(t, "lines") {
		switch rapid.IntRange(count.Nothing, 3).Draw(t, "extra") {
		case 0:
			lines = append(lines, "# "+plainWord.Draw(t, "comment"))
			comments++
		case 1:
			lines = append(lines, "")
		}
		lines = append(lines, drawnSetting(t, at))
	}
	return strings.Join(lines, "\n") + "\n", comments
}

// a .game drawn at random is converted, moved aside, and read back from
// the .game5 alone as the same configuration, with no warning, and
// every comment is in some file.
func TestConvertReadsBackWhatWasDrawn(t *testing.T) {
	most := int(held(t, "convert-drawn-most-lines"))
	base := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		game, comments := drawnGame(t, most)
		done, said := roundTrip(t, base, game)
		var carried int
		for _, made := range done.Files {
			carried += strings.Count("\n"+made.Text, "\n#")
		}
		if said != nil || carried != comments {
			t.Fatalf("differs %v, carried %d of %d comments\n%s",
				said, carried, comments, game)
		}
	})
}

// the anti-test: a drawn .game that is changed after it is converted no
// longer reads back as the same.
func TestAntiConvertReadsBackWhatWasDrawn(t *testing.T) {
	most := int(held(t, "convert-drawn-most-lines"))
	base := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		game, _ := drawnGame(t, most)
		repo, _ := converted(t, base, game)
		put(t, repo+"/.game", game+"omit one-more-line\n")
		said, err := config.Compare(repo)
		if err != nil || len(said) != count.One {
			t.Fatalf("said %v: %v\n%s", said, err, game)
		}
	})
}
