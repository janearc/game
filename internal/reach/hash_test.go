package reach_test

import (
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/reach"
)

// keyOf is a key whose sources are the files named.
func keyOf(names ...string) keys.Key {
	key := keys.Key{Package: "example.com/m/a", Sum: "ab"}
	for _, name := range names {
		key.Inputs = append(key.Inputs,
			keys.Input{Kind: keys.Source, Name: name, Digest: "d"})
	}
	return key
}

// hashed is the hashes of one file of source, by its name.
func hashed(t *testing.T, name, text string) reach.Hashes {
	t.Helper()
	tree := fstest.MapFS{name: {Data: []byte(text)}}
	got, err := reach.Snapshot(tree, keyOf(name))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// plain is a file of two functions and a variable.
const plain = `package a

var V = 1

// F says one.
func F() int {
	return 1 // one
}

func G(x int) int { return x + V }
`

// a comment, a doc comment and gofmt's spacing are no change to a
// function.
func TestAFunctionHashIsNotMovedByCommentsOrFormat(t *testing.T) {
	t.Parallel()
	was := hashed(t, "a/a.go", plain)
	now := hashed(t, "a/a.go", `package a

var V = 1

// F says one, and says it plainly.
func F() int {
		return 1 /* uno */
}

func G(x int) int {
	return x+V
}
`)
	for _, name := range []string{"a/a.go:F", "a/a.go:G"} {
		if was.Functions[name] == "" ||
			was.Functions[name] != now.Functions[name] {
			t.Errorf("%s moved: %q to %q", name, was.Functions[name],
				now.Functions[name])
		}
	}
	if was.Files["a/a.go"] != now.Files["a/a.go"] {
		t.Error("the outside of the file moved")
	}
}

// statements on one line with a semicolon are those on two lines.
func TestASemicolonIsALineEnd(t *testing.T) {
	t.Parallel()
	was := hashed(t, "a/a.go", "package a\n\nfunc F() { a := 1; _ = a }\n")
	now := hashed(t, "a/a.go",
		"package a\n\nfunc F() {\n\ta := 1\n\t_ = a\n}\n")
	if was.Functions["a/a.go:F"] != now.Functions["a/a.go:F"] {
		t.Error("a semicolon and a line end hash apart")
	}
}

func TestAntiOneTokenMovesAFunction(t *testing.T) {
	t.Parallel()
	was := hashed(t, "a/a.go", plain)
	for _, changed := range []string{
		"return 1 // one", "return 2 // one",
	} {
		now := hashed(t, "a/a.go", replaced(plain, "return 1 // one",
			changed))
		same := was.Functions["a/a.go:F"] == now.Functions["a/a.go:F"]
		if same != (changed == "return 1 // one") {
			t.Errorf("%q: the same hash is %v", changed, same)
		}
		if now.Functions["a/a.go:G"] != was.Functions["a/a.go:G"] {
			t.Error("a change to F moved G")
		}
	}
}

// replaced is text with one piece of it replaced.
func replaced(text, old, now string) string {
	if !strings.Contains(text, old) {
		panic("not in the text: " + old)
	}
	return strings.Replace(text, old, now, count.One)
}

// a new package variable moves the file's outside, and no function.
func TestANewVariableMovesTheOutside(t *testing.T) {
	t.Parallel()
	was := hashed(t, "a/a.go", plain)
	now := hashed(t, "a/a.go", plain+"\nvar W = 2\n")
	if was.Files["a/a.go"] == now.Files["a/a.go"] {
		t.Error("a new variable did not move the outside")
	}
	if !maps.Equal(was.Functions, now.Functions) {
		t.Error("a new variable moved a function")
	}
}

func TestAntiABodyDoesNotMoveTheOutside(t *testing.T) {
	t.Parallel()
	was := hashed(t, "a/a.go", plain)
	now := hashed(t, "a/a.go", replaced(plain, "return 1", "return 3"))
	if was.Files["a/a.go"] != now.Files["a/a.go"] {
		t.Error("a function's body moved the outside")
	}
}

// methods are Type.Method, past a star and type parameters; init and _
// are hashed with the file.
func TestNamesOfFunctions(t *testing.T) {
	t.Parallel()
	got := hashed(t, "a/a.go", `package a

type T struct{}
type L[K any] struct{}
type M[K, V any] struct{}

func (T) Value()          {}
func (*T) Pointer()       {}
func (L[K]) One()         {}
func (*M[K, V]) Two()     {}
func ((T)) Wrapped()      {}
func Plain()              {}
func init()               {}
func _()                  {}
`)
	want := []string{"a/a.go:L.One", "a/a.go:M.Two", "a/a.go:Plain",
		"a/a.go:T.Pointer", "a/a.go:T.Value", "a/a.go:T.Wrapped"}
	if names := slices.Sorted(maps.Keys(got.Functions)); !slices.Equal(
		names, want) {
		t.Errorf("functions %v, want %v", names, want)
	}
}

// an init's body, or a _'s, moves the outside.
func TestInitIsOutside(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"init", "_"} {
		text := "package a\n\nfunc " + name + "() { println(1) }\n"
		was := hashed(t, "a/a.go", text)
		now := hashed(t, "a/a.go", replaced(text, "1", "2"))
		if was.Files["a/a.go"] == now.Files["a/a.go"] {
			t.Errorf("%s's body did not move the outside", name)
		}
	}
}

// a directive is kept where other comments are dropped.
func TestADirectiveMovesAFunction(t *testing.T) {
	t.Parallel()
	was := hashed(t, "a/a.go", "package a\n\nfunc F() {}\n")
	now := hashed(t, "a/a.go", "package a\n\n//go:noinline\nfunc F() {}\n")
	if was.Functions["a/a.go:F"] == now.Functions["a/a.go:F"] {
		t.Error("a directive did not move the function")
	}
}

// in a file that uses cgo every comment is kept: the preamble is code.
func TestACgoPreambleMovesTheOutside(t *testing.T) {
	t.Parallel()
	text := "package a\n\n// int one() { return 1; }\nimport \"C\"\n"
	was := hashed(t, "a/a.go", text)
	now := hashed(t, "a/a.go", replaced(text, "1;", "2;"))
	if was.Files["a/a.go"] == now.Files["a/a.go"] {
		t.Error("a cgo preamble did not move the outside")
	}
}

func TestAntiACommentOutsideCgoIsNoChange(t *testing.T) {
	t.Parallel()
	text := "package a\n\n// int one() { return 1; }\nimport \"fmt\"\n" +
		"\nvar _ = fmt.Sprint\n"
	was := hashed(t, "a/a.go", text)
	now := hashed(t, "a/a.go", replaced(text, "1;", "2;"))
	if was.Files["a/a.go"] != now.Files["a/a.go"] {
		t.Error("a comment moved the outside of a file without cgo")
	}
}

// testFile is a test file of two tests, a helper, a main, an example,
// a benchmark and a fuzz target.
const testFile = `package a

import "testing"

func helper() int { return 1 }

func TestMain(m *testing.M) { m.Run() }

func TestOne(t *testing.T) { helper() }

func TestTwo(t *testing.T) {}

func Testing() {}

func ExampleF() {}

func BenchmarkF(b *testing.B) {}

func FuzzF(f *testing.F) {}
`

// the tests of a test file are known by their file, and a change to one
// moves the file whole but not its outside.
func TestATestFileIsHashedWholeAndOutside(t *testing.T) {
	t.Parallel()
	was := hashed(t, "a/a_test.go", testFile)
	want := map[string]string{"TestOne": "a/a_test.go",
		"TestTwo": "a/a_test.go"}
	if !maps.Equal(was.Tests, want) {
		t.Errorf("tests %v, want %v", was.Tests, want)
	}
	if many := len(was.Functions) + len(was.Files); many != count.Nothing {
		t.Errorf("a test file gave %d functions and files", many)
	}
	for _, change := range []string{"TestTwo(t *testing.T) {}",
		"ExampleF() {}", "BenchmarkF(b *testing.B) {}",
		"FuzzF(f *testing.F) {}"} {
		now := hashed(t, "a/a_test.go", replaced(testFile, change,
			change[:len(change)-1]+"println() }"))
		if now.TestFiles["a/a_test.go"] == was.TestFiles["a/a_test.go"] {
			t.Errorf("%s: the file did not move", change)
		}
		if now.TestOutside["a/a_test.go"] !=
			was.TestOutside["a/a_test.go"] {
			t.Errorf("%s: the outside moved", change)
		}
	}
}

func TestAntiAHelperOrMainMovesTheOutside(t *testing.T) {
	t.Parallel()
	was := hashed(t, "a/a_test.go", testFile)
	for _, change := range []string{"{ return 1", "{ m.Run()",
		"func Testing() {"} {
		now := hashed(t, "a/a_test.go", replaced(testFile, change,
			change+"; println()"))
		if now.TestOutside["a/a_test.go"] ==
			was.TestOutside["a/a_test.go"] {
			t.Errorf("%q did not move the outside", change)
		}
	}
}

// a source that is not go is not read; a go file that is missing, or
// does not parse, is an error.
func TestSnapshotReadsGoSourceOnly(t *testing.T) {
	t.Parallel()
	key := keyOf("a/a.go")
	key.Inputs = append(key.Inputs,
		keys.Input{Kind: keys.Source, Name: "a/a.s"},
		keys.Input{Kind: keys.Embed, Name: "a/e.go"})
	tree := fstest.MapFS{"a/a.go": {Data: []byte(plain)}}
	got, err := reach.Snapshot(tree, key)
	if err != nil || len(got.Files) != count.One {
		t.Errorf("snapshot: %v, files %v", err, got.Files)
	}
	if _, err := reach.Snapshot(fstest.MapFS{}, key); err == nil {
		t.Error("a missing file was not an error")
	}
	tree["a/a.go"] = &fstest.MapFile{Data: []byte("package a\nfunc {")}
	if _, err := reach.Snapshot(tree, key); err == nil {
		t.Error("a file that does not parse was not an error")
	}
}

// a file that is not there is that error, and not what parsing
// nothing says; one that is there and does not parse is not that.
func TestAMissingFileIsNotAParseError(t *testing.T) {
	t.Parallel()
	key := keyOf("a/a.go")
	_, err := reach.Snapshot(fstest.MapFS{}, key)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	tree := fstest.MapFS{"a/a.go": {Data: []byte("package a\nfunc {")}}
	_, err = reach.Snapshot(tree, key)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that does not parse: %v", err)
	}
}

// a line end between a keyword and what follows is not a space: it is
// a semicolon go puts there, and it is another program.
func TestALineEndThatSplitsAStatementMovesAFunction(t *testing.T) {
	t.Parallel()
	one := hashed(t, "a/a.go", "package a\n\nfunc F() int {\n\treturn 1\n}\n")
	two := hashed(t, "a/a.go", "package a\n\nfunc F() int {\n\treturn\n\t1\n}\n")
	if one.Functions["a/a.go:F"] == two.Functions["a/a.go:F"] {
		t.Error("return and 1 on two lines hash as one statement")
	}
	three := hashed(t, "a/a.go",
		"package a\n\nfunc F() int {\n\treturn 1\n\n\n}\n")
	if one.Functions["a/a.go:F"] != three.Functions["a/a.go:F"] {
		t.Error("blank lines moved the function")
	}
}

// a semicolon before a closing brace is left out, past a directive
// that sits between them.
func TestASemicolonBeforeACloserIsLeftOutPastADirective(t *testing.T) {
	t.Parallel()
	inline := hashed(t, "a/a.go", "package a\n\nfunc F() {\n\ta() /*line x*/ }\n")
	lines := hashed(t, "a/a.go",
		"package a\n\nfunc F() {\n\ta()\n\t/*line x*/\n}\n")
	if inline.Functions["a/a.go:F"] != lines.Functions["a/a.go:F"] {
		t.Error("a semicolon before a closing brace was kept")
	}
}

// the first token of a function is part of it, and not of the outside:
// a directive over a function is its first token, and changing it
// moves the function and leaves the file alone.
func TestAFunctionsFirstTokenIsItsOwn(t *testing.T) {
	t.Parallel()
	text := "package a\n\n//go:noinline\nfunc F() {}\n"
	was := hashed(t, "a/a.go", text)
	now := hashed(t, "a/a.go", replaced(text, "noinline", "nosplit"))
	if was.Functions["a/a.go:F"] == now.Functions["a/a.go:F"] {
		t.Error("the first token of a function did not move it")
	}
	if was.Files["a/a.go"] != now.Files["a/a.go"] {
		t.Error("the first token of a function moved the outside")
	}
}

// the end of a function is the start of what follows it: a function
// between two declarations leaves its line end in the outside, and
// without it the outside is not the same.
func TestAFunctionBetweenDeclarationsIsInTheOutside(t *testing.T) {
	t.Parallel()
	with := hashed(t, "a/a.go",
		"package a\n\nvar W = 2\n\nfunc F() {}\n\nvar V = 1\n")
	without := hashed(t, "a/a.go", "package a\n\nvar W = 2\n\nvar V = 1\n")
	if with.Files["a/a.go"] == without.Files["a/a.go"] {
		t.Error("taking a function from between two declarations " +
			"did not move the outside")
	}
}
