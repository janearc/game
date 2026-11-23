package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/count"
)

// console is where a choice among several remotes is made: the stream it
// is read from, the stream it is asked on, and whether the first is a
// terminal. a test gives game one it can drive.
type console struct {
	in   io.Reader
	errs io.Writer
	tty  bool
}

// speaking is the writer a verb is given, with the console it asks on. a
// verb that is given a plain writer asks on game's own, stdin and stderr.
type speaking struct {
	out io.Writer
	con console
}

// Write sends what a verb says to its writer.
func (given speaking) Write(said []byte) (int, error) {
	return given.out.Write(said)
}

// consoleOf is the console that comes with a verb's writer, or game's own.
func consoleOf(out io.Writer) console {
	if given, ok := out.(speaking); ok {
		return given.con
	}
	return console{in: os.Stdin, errs: os.Stderr, tty: isTerminal(os.Stdin)}
}

// isTerminal is whether a file is a character device, as a terminal is.
func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != count.Nothing
}

// kind is a kind of remote a project may have several of, and the
// variable that chooses among them.
type kind struct {
	word string
	env  string
}

// the two kinds of remote.
var (
	roadKind = kind{word: "road", env: "GAME_ROAD"}
	distKind = kind{word: "dist", env: "GAME_DIST"}
)

// several is the remotes of one kind a project's block says, in order.
type several struct {
	of       kind
	project  string
	remotes  []string
	fallback string
}

// choose is the one remote a verb uses. game never uses them all. the
// variable chooses; without it the block's default does, which the verb
// says; without one a terminal is asked; otherwise the verb is refused
// before it does anything.
//
// with none it says nothing; with one it is that one, and a variable
// that is set must still match it.
func (con console) choose(from several) (string, error) {
	given := os.Getenv(from.of.env)
	switch {
	case count.None(len(from.remotes)):
		return "", nil
	case given != "":
		return con.fromEnv(from, given)
	case len(from.remotes) == count.One:
		return from.remotes[count.First], nil
	case from.fallback != "":
		fmt.Fprintf(con.errs, "%s: the default, %s\n", from.of.word,
			from.fallback)
		return from.fallback, nil
	case con.tty:
		return con.fromTerminal(from)
	}
	return "", from.refusal()
}

// fromEnv is the remote the variable names: its number, counting from
// one, or the remote exactly as written.
func (con console) fromEnv(from several, given string) (string, error) {
	place := -count.One
	number, err := strconv.Atoi(given)
	if err == nil && number >= count.One && number <= len(from.remotes) {
		place = number - count.One
	}
	for at, remote := range from.remotes {
		if remote == given {
			place = at
		}
	}
	if place < count.First {
		numbered := strings.TrimSuffix(from.listed(), "\n")
		what := from.of.env + "=" + given
		return "", fmt.Errorf("%s matches none of the %ss of %s:\n%s",
			what, from.of.word, from.project, numbered)
	}
	if len(from.remotes) > count.One {
		fmt.Fprintf(con.errs, "%s: %s chose %d, %s\n", from.of.word,
			from.of.env, count.Next(place), from.remotes[place])
	}
	return from.remotes[place], nil
}

// fromTerminal lists the remotes numbered on stderr and reads a number
// from stdin, one byte at a time so that nothing past the line is taken.
func (con console) fromTerminal(from several) (string, error) {
	fmt.Fprintf(con.errs, "%s has several %ss; which one?\n%s%s number: ",
		from.project, from.of.word, from.listed(), from.of.word)
	line, ok := con.line()
	if !ok {
		return "", from.refusal()
	}
	number, err := strconv.Atoi(line)
	if err != nil || number < count.One || number > len(from.remotes) {
		return "", fmt.Errorf("%q is not a number from 1 to %d", line,
			len(from.remotes))
	}
	place := number - count.One
	fmt.Fprintf(con.errs, "%s: you chose %d, %s\n", from.of.word, number,
		from.remotes[place])
	return from.remotes[place], nil
}

// line is the next line of the console's input, trimmed, and whether
// there was one.
func (con console) line() (string, bool) {
	var typed strings.Builder
	one := make([]byte, count.One)
	for {
		got, err := con.in.Read(one)
		if got > count.Nothing {
			if one[count.First] == '\n' {
				return strings.TrimSpace(typed.String()), true
			}
			typed.WriteByte(one[count.First])
		}
		if err != nil {
			return strings.TrimSpace(typed.String()),
				count.Positive(typed.Len())
		}
	}
}

// listed is the remotes one to a line, numbered from one.
func (from several) listed() string {
	var text strings.Builder
	for at, remote := range from.remotes {
		fmt.Fprintf(&text, "  %d %s\n", count.Next(at), remote)
	}
	return text.String()
}

// refusal is why a verb that needs one of several remotes did not run,
// and how to say which.
func (from several) refusal() error {
	head := from.project + " has several " + from.of.word + "s and game " +
		"does not choose one for you:\n"
	return errors.New(head + from.listed() + "set " + from.of.env +
		" to one of them, by number or exactly as written")
}
