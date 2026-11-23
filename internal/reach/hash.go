package reach

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
)

// testEnding is the end of a test file's name, and goEnding of a go
// file's.
const (
	testEnding = "_test.go"
	goEnding   = ".go"
)

// directives are the comments that change what is built: they are kept
// in a hash where every other comment is dropped.
var directives = []string{"//go:", "//line ", "/*line ", "//export "}

// testPrefixes are the names go test runs or lists from a test file;
// a function of one is not a helper.
var testPrefixes = []string{"Test", "Benchmark", "Fuzz", "Example"}

// testMain is the one function of a test file named like a test that
// is not one: every test runs inside it.
const testMain = "TestMain"

// place is a line and column, as go and cover count them.
type place struct{ line, col int }

// before is whether one place is at or before another.
func (at place) before(other place) bool {
	return at.line < other.line ||
		at.line == other.line && at.col <= other.col
}

// span is where one function is in its file.
type span struct {
	name     string
	from, to place
}

// index is each go file's functions by where they are; a file read with
// no functions is there, empty.
type index map[string][]span

// lexeme is one token of a file, and where it starts.
type lexeme struct {
	offset int
	tok    token.Token
	lit    string
}

// cut is a run of a file's bytes, from and not including to.
type cut struct{ from, to int }

// parsed is one go file: its syntax and its tokens as hashed.
type parsed struct {
	name    string
	file    *ast.File
	fset    *token.FileSet
	lexemes []lexeme
}

// Snapshot is the hashes of the go source the key names, read from tree
// by the key's paths.
func Snapshot(tree fs.FS, key keys.Key) (Hashes, error) {
	hashes, _, err := read(tree, key)
	return hashes, err
}

// read is the hashes of the key's go source, and where each function of
// its files outside the tests is.
func read(tree fs.FS, key keys.Key) (Hashes, index, error) {
	got := Hashes{
		Functions: map[string]string{}, Files: map[string]string{},
		TestFiles:   map[string]string{},
		TestOutside: map[string]string{},
		Tests:       map[string]string{},
	}
	spans := index{}
	for _, in := range key.Inputs {
		if !goSource(in) {
			continue
		}
		src, err := fs.ReadFile(tree, in.Name)
		if err != nil {
			return Hashes{}, nil, err
		}
		one, err := parse(in.Name, src)
		if err != nil {
			return Hashes{}, nil, err
		}
		if strings.HasSuffix(in.Name, testEnding) {
			one.tests(got)
			continue
		}
		spans[in.Name] = one.code(got)
	}
	return got, spans, nil
}

// parse reads one go file: its syntax, and its tokens with every comment
// dropped but the directives, all of them kept in a file that uses cgo.
func parse(name string, src []byte) (parsed, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src,
		parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return parsed{}, err
	}
	cgo := usesCgo(file)
	scanned := token.NewFileSet().AddFile(name, -1, len(src))
	var scan scanner.Scanner
	var errs scanner.ErrorList
	scan.Init(scanned, src, errs.Add, scanner.ScanComments)
	var all []lexeme
	for {
		pos, tok, lit := scan.Scan()
		if tok == token.COMMENT && !cgo && !directive(lit) {
			continue
		}
		all = append(all, lexeme{scanned.Offset(pos), tok, lit})
		if tok == token.EOF {
			break
		}
	}
	return parsed{name: name, file: file, fset: fset,
		lexemes: settled(all)}, errs.Err()
}

// usesCgo is whether a file imports "C": its comments are then code.
func usesCgo(file *ast.File) bool {
	for _, spec := range file.Imports {
		if path, _ := strconv.Unquote(spec.Path.Value); path == "C" {
			return true
		}
	}
	return false
}

// directive is whether a comment is one that changes what is built.
func directive(comment string) bool {
	for _, prefix := range directives {
		if strings.HasPrefix(comment, prefix) {
			return true
		}
	}
	return false
}

// settled is the tokens with the end of the file dropped, and the
// semicolons made alike: a line's end and a ";" are one, and one before
// a closing brace or parenthesis, which go lets be left out, is not
// there. so a change gofmt alone would make is no change.
func settled(all []lexeme) []lexeme {
	var got []lexeme
	for at, one := range all {
		if one.tok == token.EOF {
			break
		}
		if one.tok != token.SEMICOLON {
			got = append(got, one)
			continue
		}
		if !closes(all[count.Next(at):]) {
			got = append(got, lexeme{one.offset, one.tok, ";"})
		}
	}
	return got
}

// closers are the tokens a semicolon may be left out before.
var closers = []token.Token{token.RBRACE, token.RPAREN, token.EOF}

// closes is whether the next token that is not a comment closes a
// brace or parenthesis, or ends the file.
func closes(rest []lexeme) bool {
	at := slices.IndexFunc(rest, func(one lexeme) bool {
		return one.tok != token.COMMENT
	})
	return at < count.Nothing || slices.Contains(closers, rest[at].tok)
}

// offset is where a position is in the file's bytes.
func (one parsed) offset(pos token.Pos) int {
	return one.fset.File(pos).Offset(pos)
}

// placeOf is a position as a line and column.
func (one parsed) placeOf(pos token.Pos) place {
	at := one.fset.Position(pos)
	return place{at.Line, at.Column}
}

// cutOf is the run of bytes a declaration is, its doc comment too.
func (one parsed) cutOf(decl *ast.FuncDecl) cut {
	from := decl.Pos()
	if decl.Doc != nil {
		from = decl.Doc.Pos()
	}
	return cut{one.offset(from), one.offset(decl.End())}
}

// hash is the sha256 of the tokens inside a run, in hex.
func (one parsed) hash(inside cut) string {
	first := sort.Search(len(one.lexemes), func(at int) bool {
		return one.lexemes[at].offset >= inside.from
	})
	last := sort.Search(len(one.lexemes), func(at int) bool {
		return one.lexemes[at].offset >= inside.to
	})
	one.lexemes = one.lexemes[first:last]
	return one.hashOf(func(int) bool { return true })
}

// hashOutside is the sha256 of the tokens outside every run, in hex.
func (one parsed) hashOutside(left []cut) string {
	// Declarations and their cuts are in source order, as are lexemes.
	at := 0
	return one.hashOf(func(offset int) bool {
		for at < len(left) && left[at].to <= offset {
			at++
		}
		return at == len(left) || offset < left[at].from
	})
}

// hashOf is the sha256 of the tokens kept, each its kind and its text
// with the text's length, in hex.
func (one parsed) hashOf(kept func(offset int) bool) string {
	h := sha256.New()
	for _, lex := range one.lexemes {
		if kept(lex.offset) {
			fmt.Fprintf(h, "%d %d:%s\n", lex.tok, len(lex.lit),
				lex.lit)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// funcName is a function's name, a method's as Type.Method.
func funcName(decl *ast.FuncDecl) string {
	if decl.Recv == nil || count.None(len(decl.Recv.List)) {
		return decl.Name.Name
	}
	return typeName(decl.Recv.List[0].Type) + "." + decl.Name.Name
}

// typeName is the name of a receiver's type, past a star, brackets of
// type parameters and parentheses.
func typeName(expr ast.Expr) string {
	switch typed := expr.(type) {
	case *ast.StarExpr:
		return typeName(typed.X)
	case *ast.IndexExpr:
		return typeName(typed.X)
	case *ast.IndexListExpr:
		return typeName(typed.X)
	case *ast.ParenExpr:
		return typeName(typed.X)
	case *ast.Ident:
		return typed.Name
	}
	return "?"
}

// outsideAlways is whether a function is hashed with its file and not
// by itself: init, which runs whatever a test calls, and _, which
// nothing calls.
func outsideAlways(decl *ast.FuncDecl) bool {
	name := decl.Name.Name
	return name == "_" || name == "init" && decl.Recv == nil
}

// code hashes a file outside the tests into got: each function, and
// the file outside them. it gives where every function is.
func (one parsed) code(got Hashes) []span {
	spans := []span{}
	var left []cut
	for _, decl := range one.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name := funcName(fn)
		spans = append(spans, span{name, one.placeOf(fn.Pos()),
			one.placeOf(fn.End())})
		if outsideAlways(fn) {
			continue
		}
		inside := one.cutOf(fn)
		got.Functions[one.name+":"+name] = one.hash(inside)
		left = append(left, inside)
	}
	got.Files[one.name] = one.hashOutside(left)
	return spans
}

// tests hashes a test file into got: whole, and outside its tests, and
// the file of each test.
func (one parsed) tests(got Hashes) {
	var left []cut
	for _, decl := range one.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name == testMain {
			continue
		}
		name := fn.Name.Name
		if isTest(name, "Test") {
			got.Tests[name] = one.name
		}
		for _, prefix := range testPrefixes {
			if isTest(name, prefix) {
				left = append(left, one.cutOf(fn))
				break
			}
		}
	}
	got.TestFiles[one.name] = one.hashOf(func(int) bool { return true })
	got.TestOutside[one.name] = one.hashOutside(left)
}

// isTest is whether a name is one go test takes for its prefix: the
// prefix, then nothing or anything but a lower-case letter.
func isTest(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok || rest == "" {
		return ok
	}
	first, _ := utf8.DecodeRuneInString(rest)
	return !unicode.IsLower(first)
}

// goSource is whether an input is a go source file.
func goSource(in keys.Input) bool {
	return in.Kind == keys.Source && strings.HasSuffix(in.Name, goEnding)
}
