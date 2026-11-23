package config

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/janearc/game/internal/count"
)

// keyed are the settings a value reaches by their key, as $author: their
// value in the same file, as given.
var keyed = []string{"author", "name", "license", "words"}

// site is where a value is read: the line it is on and the key it is
// under, so a refusal is named as every other is.
type site struct {
	at  int
	key string
}

// entry is one name a value may use, with the text it stands for and the
// line it was said on.
type entry struct {
	text string
	at   int
}

// scope is the names one file's values may use: the vars it defines and
// the key settings it says. a var may use any other of the same file,
// whichever line it is on, so the names are all read before any is used.
type scope struct {
	path    string
	names   map[string]entry
	done    map[string]string
	broken  map[string]bool
	refused []refusal
}

// newScope reads the names a file defines: its vars, and its key
// settings. a var that cannot stand is refused where it is said.
func newScope(path string, got file) *scope {
	here := &scope{
		path: path, names: map[string]entry{},
		done: map[string]string{}, broken: map[string]bool{},
	}
	for _, said := range got.Var {
		here.define(said)
	}
	here.say("author", got.Author)
	here.say("name", got.Name)
	here.say("license", got.License)
	here.say("words", got.Words)
	return here
}

// say makes a key setting a name, if the file said it.
func (here *scope) say(key string, said spoken) {
	if said.At != count.Nothing {
		here.names[key] = entry{text: said.Value, at: said.At}
	}
}

// define reads one var line: its name, then its value.
func (here *scope) define(said spoken) {
	name, text, _ := strings.Cut(said.Value, " ")
	text = unquoted(text)
	where := site{at: said.At, key: "var"}
	if !validName(name) {
		here.refuse(where, "%q is not a name: a name is letters, "+
			"digits and underscores, starting with a letter", name)
		return
	}
	if slices.Contains(keyed, name) {
		here.refuse(where, "%s is the %s setting's name, and a var "+
			"may not hide it", name, name)
		return
	}
	if first, held := here.names[name]; held {
		here.refuse(where, "%s is defined twice, first at line %d",
			name, first.at)
		return
	}
	here.names[name] = entry{text: text, at: said.At}
}

// validName is whether a name is letters, digits and underscores,
// starting with a letter.
func validName(name string) bool {
	for place, char := range name {
		lower := char >= 'a' && char <= 'z'
		upper := char >= 'A' && char <= 'Z'
		letter := lower || upper
		digit := char >= '0' && char <= '9' || char == '_'
		if !letter && (place == count.First || !digit) {
			return false
		}
	}
	return count.Positive(len(name))
}

// refuse records a refusal at a line.
func (here *scope) refuse(where site, format string, args ...any) {
	why := fmt.Sprintf(format, args...)
	here.refused = append(here.refused, refusal{where.at, fmt.Errorf(
		"%s:%d: %s: %s", here.path, where.at, where.key, why)})
}

// settle uses every var once, so a var that cannot stand is refused where
// it is said, whether or not anything uses it.
func (here *scope) settle(vars []spoken) {
	for _, said := range vars {
		name, _, _ := strings.Cut(said.Value, " ")
		if one, held := here.names[name]; held && one.at == said.At {
			here.value(name, site{at: said.At, key: "var"}, nil)
		}
	}
}

// text is a value with every $NAME, ${NAME} and $$ in it read. it says
// whether it could; when it could not the refusal is recorded.
func (here *scope) text(in string, where site, via []string) (string, bool) {
	var out strings.Builder
	rest := in
	for {
		before, after, found := strings.Cut(rest, "$")
		out.WriteString(before)
		if !found {
			return out.String(), true
		}
		name, next, err := reference(after)
		if err != nil {
			here.refuse(where, "%v", err)
			return "", false
		}
		rest = next
		if name == "" {
			out.WriteString("$")
			continue
		}
		got, ok := here.value(name, where, via)
		if !ok {
			return "", false
		}
		out.WriteString(got)
	}
}

// wantsName is what a braced reference says when its braces hold no name.
const wantsName = "} wants a name, as in ${NAME}"

// reference reads what follows a dollar: the name it makes, and the rest.
// a second dollar makes no name; it is the dollar. a dollar that a letter
// or a brace does not follow is refused: game 0.5.0 breaks it on purpose.
func reference(after string) (name, rest string, err error) {
	if dollar, second := strings.CutPrefix(after, "$"); second {
		return "", dollar, nil
	}
	if strings.HasPrefix(after, "{") {
		inside, more, braced := strings.Cut(after, "}")
		opened := strings.TrimPrefix(inside, "{")
		if !braced {
			bad := "${" + opened + " has no closing brace"
			return "", "", errors.New(bad)
		}
		if !validName(opened) {
			bad := "${" + opened + wantsName
			return "", "", errors.New(bad)
		}
		return opened, more, nil
	}
	end := count.Nothing
	for end < len(after) && validName(after[:count.Next(end)]) {
		end++
	}
	if count.None(end) {
		return "", "", errors.New("a $ wants a name, as in $NAME or " +
			"${NAME}; write $$ for a dollar")
	}
	return after[:end], after[end:], nil
}

// value is one name's text, with its own names read. it says whether it
// could; a name used from another line that was refused is said there.
func (here *scope) value(name string, where site, via []string) (string, bool) {
	said, held := here.names[name]
	if !held {
		here.refuse(where, "%s is no var: the vars here are %s",
			name, here.listed())
		return "", false
	}
	if got, read := here.done[name]; read {
		return got, true
	}
	own := said.at == where.at
	if here.broken[name] {
		here.noteRefused(own, where, name)
		return "", false
	}
	if slices.Contains(via, name) {
		here.refuse(where, "%s refers to itself", name)
		return "", false
	}
	inside := site{at: said.at, key: keyOf(name)}
	got, ok := here.text(said.text, inside, append(via, name))
	if !ok {
		here.broken[name] = true
		here.noteRefused(own, where, name)
		return "", false
	}
	here.done[name] = got
	return got, true
}

// noteRefused says, at a line that used a name, that the name was refused
// where it is said. a name used on its own line says nothing more.
func (here *scope) noteRefused(own bool, where site, name string) {
	if !own {
		here.refuse(where, "%s is refused at line %d", name,
			here.names[name].at)
	}
}

// keyOf is the key a name's line is under: var, or the setting itself.
func keyOf(name string) string {
	if slices.Contains(keyed, name) {
		return name
	}
	return "var"
}

// listed is the names the file has, sorted, for a refusal to say.
func (here *scope) listed() string {
	names := make([]string, count.Nothing, len(here.names))
	for name := range here.names {
		names = append(names, name)
	}
	sort.Strings(names)
	if count.None(len(names)) {
		return "none"
	}
	return strings.Join(names, ", ")
}
