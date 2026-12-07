// Package seal seals a text file as puzzlemouth's doc/verbs.md says a
// config is sealed: the file is hashed and the seal is written as its
// last line, as a comment, with no file beside it.
//
// checking a file says one of three things: sealed and unchanged, changed
// since it was sealed, or not sealed. an agent's seal is the hash with
// its session.
//
// pzm declares `seal` and does not build it (v0.1.4, and nowhere on its
// road). this is the format in one small package with no other imports
// inside game, so it can move into pzm. signing with ssh-keygen -Y sign
// is not here.
package seal

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Mark begins the seal line. the line is a comment in game's format,
// which `#` at the start of a line begins.
const Mark = "# seal sha256:"

// sessionMark is where a seal that has a session says it, after the hash.
const sessionMark = " session:"

// State is what checking a file finds.
type State int

// the three answers.
const (
	NotSealed State = iota
	Unchanged
	Changed
)

// states are the words each answer is said in.
var states = [...]string{
	NotSealed: "not sealed",
	Unchanged: "sealed and unchanged",
	Changed:   "changed since it was sealed",
}

// String is the answer in words.
func (state State) String() string {
	return states[state]
}

// digest is the sha256 of the text above the seal line, in hex.
func digest(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// Seal is the body with its seal as the last line. the body ends in a
// newline first if it does not. a session, when the seal is an agent's,
// follows the hash on the same line. sealing a sealed file seals what is
// above its old seal: the old seal line is dropped.
func Seal(body, session string) string {
	body = Body(body)
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	line := Mark + digest(body)
	if session != "" {
		line += sessionMark + session
	}
	return body + line + "\n"
}

// lastLine is the text's last line without its newline, and where it
// begins.
func lastLine(text string) (string, int) {
	trimmed := strings.TrimSuffix(text, "\n")
	at := strings.LastIndex(trimmed, "\n") + 1
	return trimmed[at:], at
}

// Body is the text above its seal line, or the text whole when it has
// none.
func Body(text string) string {
	line, at := lastLine(text)
	if !strings.HasPrefix(line, Mark) {
		return text
	}
	return text[:at]
}

// Check is what the text is: sealed and unchanged when its last line is
// a seal of the text above it, changed since it was sealed when that line
// is a seal of something else, and not sealed when it has no such line.
func Check(text string) State {
	line, at := lastLine(text)
	hash, found := strings.CutPrefix(line, Mark)
	if !found {
		return NotSealed
	}
	hash, _, _ = strings.Cut(hash, sessionMark)
	if hash == digest(text[:at]) {
		return Unchanged
	}
	return Changed
}
