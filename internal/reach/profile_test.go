package reach

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/janearc/game/internal/keys"
)

// source is a file of a function, a method with a function literal in
// it, an empty function and a variable holding a literal.
const source = `package a

func F() int {
	return 1
}

func (t *T) M() func() int {
	return func() int {
		return 2
	}
}

func Empty() {}

var V = func() int { return 3 }

type T struct{}
`

// indexed is where the functions of source are.
func indexed(t *testing.T) index {
	t.Helper()
	key := keys.Key{Inputs: []keys.Input{
		{Kind: keys.Source, Name: "a/a.go"}}}
	_, where, err := read(fstest.MapFS{"a/a.go": {Data: []byte(source)}},
		key)
	if err != nil {
		t.Fatal(err)
	}
	return where
}

// profileOf is a profile in set mode of the lines given.
func profileOf(lines ...string) string {
	text := "mode: set\n"
	for _, line := range lines {
		text += line + "\n"
	}
	return text
}

// each block is in the function it is written in: a literal's in the
// method around it, an empty body in its function. a block outside any
// function, or of a file outside the module, is in none.
func TestABlockIsInItsFunction(t *testing.T) {
	t.Parallel()
	found, err := blocks(profileOf(
		"example.com/m/a/a.go:3.14,5.2 1 1",
		"example.com/m/a/a.go:7.28,8.20 1 0",
		"example.com/m/a/a.go:8.20,10.3 1 1",
		"example.com/m/a/a.go:13.15,13.16 0 1",
		"example.com/m/a/a.go:15.20,15.32 1 1",
		"other.org/x/x.go:1.1,2.2 1 1",
	), "example.com/m")
	if err != nil {
		t.Fatal(err)
	}
	ran, measured, known := functionsOf(found, indexed(t))
	wantRan := []string{"a/a.go:Empty", "a/a.go:F", "a/a.go:T.M"}
	if !slices.Equal(ran, wantRan) || !known {
		t.Errorf("ran %v (known %v), want %v", ran, known, wantRan)
	}
	if !slices.Equal(measured, wantRan) {
		t.Errorf("measured %v, want %v", measured, wantRan)
	}
}

// a block that did not run is measured and not reached.
func TestAntiABlockThatDidNotRunIsNotReached(t *testing.T) {
	t.Parallel()
	found, err := blocks(profileOf("example.com/m/a/a.go:3.14,5.2 1 0"),
		"example.com/m")
	ran, measured, known := functionsOf(found, indexed(t))
	if err != nil || ran != nil || !known ||
		!slices.Equal(measured, []string{"a/a.go:F"}) {
		t.Errorf("ran %v, measured %v, known %v, %v", ran, measured,
			known, err)
	}
}

// a block that ran in a file that was not read makes what ran unknown;
// one that did not run there does not.
func TestABlockInAFileNotReadIsNotKnown(t *testing.T) {
	t.Parallel()
	for _, ran := range []string{"0", "1"} {
		found, _ := blocks(profileOf(
			"example.com/m/b/b.go:3.14,5.2 1 "+ran), "example.com/m")
		_, _, known := functionsOf(found, indexed(t))
		if known != (ran == "0") {
			t.Errorf("count %s: known is %v", ran, known)
		}
	}
}

// a profile without its mode line, or with a line that is not a block,
// does not read.
func TestAProfileThatIsNotOneIsAnError(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{
		"",
		"example.com/m/a/a.go:3.14,5.2 1 1\n",
		profileOf("no colon here"),
		profileOf("example.com/m/a/a.go:three"),
	} {
		if _, err := blocks(bad, "example.com/m"); err == nil {
			t.Errorf("%q read as a profile", bad)
		}
	}
}

// the module's own package has its files at the top.
func TestTheModulesOwnPackage(t *testing.T) {
	t.Parallel()
	found, err := blocks(profileOf("example.com/m/m.go:1.1,2.2 1 1"),
		"example.com/m")
	if err != nil || len(found) != 1 || found[0].file != "m.go" {
		t.Errorf("blocks %v, %v", found, err)
	}
	if packageDir("example.com/m", "example.com/m") != "." ||
		packageArg(".") != "." || packageArg("a/b") != "./a/b" ||
		packageDir("example.com/m", "example.com/m/a/b") != "a/b" {
		t.Error("the module's package is not at its top")
	}
}

// typeName gives a mark for a receiver no parse gives.
func TestATypeNameOfNothingKnown(t *testing.T) {
	t.Parallel()
	if got := typeName(nil); got != "?" {
		t.Errorf("type name %q", got)
	}
}

// a line with no colon is not a block, and says only that; a line that
// starts at its colon is a block of a file with no name, outside the
// module, and is passed over.
func TestAProfileLineWithNoFileIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"3.14,5.2 1 1", "no colon here"} {
		_, err := blocks(profileOf(line), "example.com/m")
		if err == nil || errors.Unwrap(err) != nil {
			t.Errorf("%q: error %v", line, err)
		}
	}
	found, err := blocks(profileOf(":3.14,5.2 1 1"), "example.com/m")
	if err != nil || len(found) != 0 {
		t.Errorf("a block of no file: %v, %v", found, err)
	}
}

// anti: a line with a colon and no block after it is refused, and says
// why it did not read.
func TestAntiAProfileLineWithNoBlockSaysWhy(t *testing.T) {
	t.Parallel()
	_, err := blocks(profileOf("example.com/m/a/a.go:three"),
		"example.com/m")
	if err == nil || errors.Unwrap(err) == nil {
		t.Errorf("error %v", err)
	}
}

// a place is before another when it is on an earlier line, or the same
// line and no further along it; a place is before itself.
func TestAPlaceIsBeforeWhatIsAtOrAfterIt(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		at, other place
		want      bool
	}{
		{place{3, 5}, place{4, 1}, true},
		{place{3, 5}, place{4, 9}, true},
		{place{3, 5}, place{3, 9}, true},
		{place{3, 5}, place{3, 5}, true},
		{place{3, 5}, place{3, 4}, false},
		{place{3, 5}, place{2, 9}, false},
		{place{3, 1}, place{2, 5}, false},
		{place{4, 5}, place{3, 1}, false},
		{place{4, 1}, place{3, 5}, false},
	} {
		if got := row.at.before(row.other); got != row.want {
			t.Errorf("%v before %v is %v", row.at, row.other, got)
		}
	}
}

// a block belongs to a function when it starts within it, the first
// and the last place of it too, and to none before it or after it.
func TestABlockAtTheEdgesOfAFunction(t *testing.T) {
	t.Parallel()
	where := indexed(t)
	fn := where["a/a.go"][0]
	if fn.name != "F" {
		t.Fatalf("the first function is %s", fn.name)
	}
	for _, row := range []struct {
		at   place
		want []string
	}{
		{fn.from, []string{"a/a.go:F"}},
		{fn.to, []string{"a/a.go:F"}},
		{place{fn.from.line - 1, fn.from.col + 4}, nil},
		{place{fn.to.line + 1, fn.from.col}, nil},
		{place{fn.to.line, fn.to.col + 1}, nil},
	} {
		line := fmt.Sprintf("example.com/m/a/a.go:%d.%d,%d.%d 1 1",
			row.at.line, row.at.col, row.at.line, row.at.col+1)
		found, err := blocks(profileOf(line), "example.com/m")
		if err != nil {
			t.Fatal(err)
		}
		ran, _, _ := functionsOf(found, where)
		if !slices.Equal(ran, row.want) {
			t.Errorf("a block at %v is in %v, want %v", row.at, ran,
				row.want)
		}
	}
}
