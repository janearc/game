package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/stack"
	"github.com/pkoukk/tiktoken-go"
	tokenloader "github.com/pkoukk/tiktoken-go-loader"
)

// o200k is the encoder tokens are counted with: o200k_base, read from
// the vocabulary built into game, so a count never touches the network.
// Claude's own vocabulary is not published, so it is a proxy for Claude.
// the loader is the package's own, so it is set and read once.
var o200k = sync.OnceValues(func() (*tiktoken.Tiktoken, error) {
	tiktoken.SetBpeLoader(tokenloader.NewOfflineLoader())
	return tiktoken.GetEncoding(tiktoken.MODEL_O200K_BASE)
})

// size is one member's tracked lines: go code, go tests, markdown, and
// every file that is text, those included; the o200k tokens of the
// text, in all and by file; and the statements its tests ran, of all.
type size struct {
	code, tests, markdown, text, tokens int
	covered, statements                 int
	files                               []tokened
}

// add is another member's counts added to these, its files left out.
func (total *size) add(more size) {
	total.code += more.code
	total.tests += more.tests
	total.markdown += more.markdown
	total.text += more.text
	total.tokens += more.tokens
	total.covered += more.covered
	total.statements += more.statements
}

// tokened is one file's o200k tokens, by its path in the member.
type tokened struct {
	path   string
	tokens int
}

// sizing is a member to size: its name, and the statements its tests
// ran, of all it has, when its child said.
type sizing struct {
	name                string
	covered, statements int
}

// sizingOf is each row of a stack build as a member to size.
func sizingOf(rows []stack.Row) []sizing {
	members := make([]sizing, count.Nothing, len(rows))
	for _, row := range rows {
		members = append(members, sizing{name: row.Name(),
			covered: row.Covered(), statements: row.Statements()})
	}
	return members
}

// binaryWindow is how many bytes of a file git looks at for a NUL before
// it calls the file binary, as git defines it.
const binaryWindow = 8000

// sizeOf counts the lines and the tokens of the files git tracks in dir,
// as they are on disk. a file is text when its first 8000 bytes hold no
// NUL, as git reads it; links and submodules are not counted.
func sizeOf(dir string, enc *tiktoken.Tiktoken) (size, error) {
	var sized size
	listed, err := repo.At(dir, repo.Exec()).Raw("ls-files", "-z")
	if err != nil {
		return sized, fmt.Errorf("%s: %w", dir, err)
	}
	for _, name := range strings.Split(listed, "\x00") {
		if name == "" {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			// a file a patch took away
			continue
		}
		if err != nil {
			return sized, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return sized, err
		}
		head := body[:min(len(body), binaryWindow)]
		if bytes.IndexByte(head, 0) >= count.Nothing {
			continue
		}
		sized.take(name, body, enc)
	}
	return sized, nil
}

// take counts one text file: its lines, under what kind it is, and its
// tokens, in all and by its path. no special tokens are allowed or
// refused, so text that names one is counted as the text it is.
func (sized *size) take(name string, body []byte, enc *tiktoken.Tiktoken) {
	lines := bytes.Count(body, []byte("\n"))
	sized.text += lines
	tokens := len(enc.Encode(string(body), nil, nil))
	sized.tokens += tokens
	sized.files = append(sized.files, tokened{name, tokens})
	switch {
	case strings.HasSuffix(name, "_test.go"):
		sized.tests += lines
	case strings.HasSuffix(name, ".go"):
		sized.code += lines
	case strings.HasSuffix(name, ".md"):
		sized.markdown += lines
	}
}

// sizesHeading is the sizes table's first line, and sizesFoot its last,
// which says what the tokens are.
const (
	sizesHeading = "member         go code go tests markdown all text " +
		"tests/code  cover o200k tokens"
	sizesFoot = "o200k tokens are o200k_base's, exact for it; " +
		"Claude's vocabulary is not\npublished, so for Claude " +
		"they are a proxy.\n"
)

// tellSizes says each member's size, coverage and o200k tokens, and the
// stack's, and keeps the table in bin/stack/sizes.txt under root and
// each file's tokens in tokens.txt beside it. a member that was never
// placed has no row, and one git cannot list says why.
func tellSizes(out io.Writer, root string, members []sizing,
	work string) error {
	enc, err := o200k()
	if err != nil {
		return fmt.Errorf("the o200k vocabulary: %w", err)
	}
	var table, files strings.Builder
	table.WriteString(sizesHeading + "\n")
	files.WriteString("o200k tokens  file, by member\n")
	var total size
	for _, member := range members {
		dir := filepath.Join(work, member.name)
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		sized, err := sizeOf(dir, enc)
		if err != nil {
			// a report is no reason for the build to fail
			fmt.Fprintf(&table, "%-13s not sized: %v\n",
				member.name, err)
			continue
		}
		sized.covered = member.covered
		sized.statements = member.statements
		table.WriteString(sizeLine(member.name, sized))
		for _, file := range sized.files {
			fmt.Fprintf(&files, "%12s  %s/%s\n",
				thousands(file.tokens), member.name, file.path)
		}
		total.add(sized)
	}
	table.WriteString(sizeLine("total", total))
	table.WriteString("\n" + sizesFoot)
	fmt.Fprint(out, table.String())
	return keepSizes(root, table.String(), files.String())
}

// keepSizes writes the table and the files' tokens into bin/stack under
// root, as sizes.txt and tokens.txt.
func keepSizes(root, table, files string) error {
	kept := filepath.Join(root, "bin", "stack")
	if err := makeBin(root); err != nil {
		return err
	}
	if err := os.MkdirAll(kept, folderMode); err != nil {
		return err
	}
	err := os.WriteFile(filepath.Join(kept, "sizes.txt"), []byte(table),
		ownerWrites)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(kept, "tokens.txt"), []byte(files),
		ownerWrites)
}

// sizeLine is one row of the sizes table, eighty columns wide. tests to
// code is a ratio, and cover a percent of statements; each is a dash
// with nothing to divide.
func sizeLine(name string, sized size) string {
	ratio, cover := "-", "-"
	if count.Positive(sized.code) {
		ratio = fmt.Sprintf("%.2f",
			float64(sized.tests)/float64(sized.code))
	}
	if count.Positive(sized.statements) {
		cover = fmt.Sprintf("%.1f%%",
			whole*float64(sized.covered)/float64(sized.statements))
	}
	return fmt.Sprintf("%-13s %8s %8s %8s %8s %10s %6s %12s\n", name,
		thousands(sized.code), thousands(sized.tests),
		thousands(sized.markdown), thousands(sized.text), ratio, cover,
		thousands(sized.tokens))
}

// perComma is how many digits a comma sets off, as the thousands are
// written.
const perComma = 3

// thousands is a count with a comma between each three digits.
func thousands(number int) string {
	digits := strconv.Itoa(number)
	var out []byte
	for i := range digits {
		left := len(digits) - i
		if i > count.Nothing && left%perComma == count.Nothing {
			out = append(out, ',')
		}
		out = append(out, digits[i])
	}
	return string(out)
}
