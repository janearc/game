package reach

import (
	"go/ast"
	"go/token"
	"testing"
)

// A cut's endpoints and the gaps between cuts must hash exactly as they
// did before the ordered token walk, including kept directives.
func TestOrderedCutsKeepTheSameHashes(t *testing.T) {
	source := "package a\nvar A = 1\n//go:noinline\nfunc A1() {}\n" +
		"var B = 2\nfunc B1() { println(B) }\nfunc init() {}\n"
	one, err := parse("a.go", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	var cuts []cut
	for _, declaration := range one.file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || outsideAlways(function) {
			continue
		}
		inside := one.cutOf(function)
		cuts = append(cuts, inside)
		want := one.hashOf(func(offset int) bool {
			return inside.from <= offset && offset < inside.to
		})
		if got := one.hash(inside); got != want {
			t.Errorf("%s: hash %s, want %s", function.Name.Name, got, want)
		}
	}
	want := one.hashOf(func(offset int) bool {
		for _, inside := range cuts {
			if inside.from <= offset && offset < inside.to {
				return false
			}
		}
		return true
	})
	if got := one.hashOutside(cuts); got != want {
		t.Errorf("outside hash %s, want %s", got, want)
	}
}

// the tokens a file is hashed by do not hold its end, and a file's
// last semicolon, a function's line end, is not there either.
func TestTheTokensOfAFileEndBeforeItsEnd(t *testing.T) {
	t.Parallel()
	one, err := parse("a.go", []byte("package a\n\nfunc F() {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, lex := range one.lexemes {
		if lex.tok == token.EOF {
			t.Errorf("the end of the file is a token: %+v", lex)
		}
	}
	last := one.lexemes[len(one.lexemes)-1]
	if last.tok != token.RBRACE {
		t.Errorf("the last token is %v", last.tok)
	}
}

// what follows a semicolon closes it when it is a brace or a
// parenthesis, or nothing, past comments.
func TestWhatClosesASemicolon(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		rest []lexeme
		want bool
	}{
		{nil, true},
		{[]lexeme{{0, token.EOF, ""}}, true},
		{[]lexeme{{0, token.RBRACE, "}"}}, true},
		{[]lexeme{{0, token.RPAREN, ")"}}, true},
		{[]lexeme{{0, token.COMMENT, "//go:x"}}, true},
		{[]lexeme{{0, token.COMMENT, "//go:x"},
			{0, token.RBRACE, "}"}}, true},
		{[]lexeme{{0, token.IDENT, "x"}}, false},
		{[]lexeme{{0, token.COMMENT, "//go:x"},
			{0, token.IDENT, "x"}}, false},
	} {
		if got := closes(row.rest); got != row.want {
			t.Errorf("closes %v is %v", row.rest, got)
		}
	}
}
