package fingerprint

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/signature"
)

// pathspecFiled leaves filed fingerprints out of the dirty check: a
// release before v0.5.7 wrote its own in the working tree, and that one
// must not make the tree the next release is taken of dirty.
const pathspecFiled = ":(exclude,glob)" + Folder + "/" + FilePrefix + "*" +
	FileSuffix

// CountTests inventories test declarations in one tracked test file: its
// top level functions named Test or Fuzz and then not a lower case letter,
// taking the matching *T or *F parameter. Subtests and the *M harness are
// excluded.
func CountTests(body []byte) (int, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", body,
		parser.SkipObjectResolution)
	if err != nil {
		return 0, err
	}
	var tests int
	for _, decl := range file.Decls {
		if function, ok := decl.(*ast.FuncDecl); ok && isTest(function) {
			tests++
		}
	}
	return tests, nil
}

// isTest is whether a declaration is a function go test runs.
func isTest(function *ast.FuncDecl) bool {
	if function.Recv != nil || function.Type.Params.NumFields() != 1 ||
		function.Type.Results.NumFields() != 0 ||
		function.Type.TypeParams.NumFields() != 0 {
		return false
	}
	pointer, ok := function.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	var arg string
	switch typ := pointer.X.(type) {
	case *ast.Ident:
		arg = typ.Name
	case *ast.SelectorExpr:
		arg = typ.Sel.Name
	}
	var prefix string
	switch arg {
	case "T":
		prefix = "Test"
	case "F":
		prefix = "Fuzz"
	default:
		return false
	}
	rest, found := strings.CutPrefix(function.Name.Name, prefix)
	next, _ := utf8.DecodeRuneInString(rest)
	return found && !unicode.IsLower(next)
}

// goes is whether a tracked file is Go that go builds: Go or a Go test,
// outside any testdata, dot or underscore directory.
func goes(name string) bool {
	switch signature.Of(name) {
	case signature.Go, signature.GoTest:
	default:
		return false
	}
	for _, part := range strings.Split(path.Dir(name), "/") {
		if part == "testdata" || (part != "." &&
			strings.ContainsAny(part[:1], "._")) {
			return false
		}
	}
	return true
}

// Walk says what the repository is at and reads the Go files git
// tracks, through an os.Root on it. the order of the files is git's, and
// Build does not depend on it.
//
// a tracked file that is gone, or not a plain file, is skipped; a test
// file that does not parse is an error that names it, since a count that
// left it out would be a wrong count.
func Walk(here repo.Repo) (Identity, []Source, error) {
	who, err := identify(here)
	if err != nil {
		return who, nil, err
	}
	root, err := os.OpenRoot(here.Dir())
	if err != nil {
		return who, nil, err
	}
	defer root.Close()
	listed, err := here.Raw("ls-files", "-z")
	if err != nil {
		return who, nil, err
	}
	var sources []Source
	for _, name := range strings.Split(listed, "\x00") {
		if name == "" || !goes(name) {
			continue
		}
		source, ok, err := sourceOf(root, name)
		if err != nil {
			return who, nil, fmt.Errorf("fingerprint: %s: %w", name, err)
		}
		if ok {
			sources = append(sources, source)
		}
	}
	return who, sources, nil
}

// identify is the commit and tree of HEAD, and whether the tracked files
// differ from it.
func identify(here repo.Repo) (Identity, error) {
	commit, err := here.Git("rev-parse", "--verify", "HEAD")
	if err != nil {
		return Identity{}, err
	}
	tree, err := here.Tree("HEAD")
	if err != nil {
		return Identity{}, err
	}
	clean, err := Clean(here)
	if err != nil {
		return Identity{}, err
	}
	return Identity{Commit: commit, Tree: tree, Dirty: !clean}, nil
}

// Clean is whether the working tree has no change, tracked or untracked,
// that is not a filed fingerprint. a release now carries its own in the
// release commit, but those before v0.5.7 left one in the tree, and the
// next release must not find the tree dirty for it.
func Clean(here repo.Repo) (bool, error) {
	changes, err := here.Git("status", "--porcelain", "--", ".",
		pathspecFiled)
	return changes == "", err
}

// sourceOf is the Go in a file, and false for one that is not there, is
// not a plain file or is binary.
func sourceOf(root *os.Root, name string) (Source, bool, error) {
	info, err := root.Lstat(name)
	if os.IsNotExist(err) || (err == nil && !info.Mode().IsRegular()) {
		return Source{}, false, nil
	}
	if err != nil {
		return Source{}, false, err
	}
	body, err := root.ReadFile(name)
	if err != nil {
		return Source{}, false, err
	}
	lines, binary := signature.Lines(body)
	if binary {
		return Source{}, false, nil
	}
	source := Source{Dir: path.Dir(name)}
	if signature.Of(name) == signature.Go {
		source.Code = lines
		return source, true, nil
	}
	source.Tests = lines
	source.Functions, err = CountTests(body)
	return source, err == nil, err
}
