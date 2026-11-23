package signature

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/count"
)

// widest is how many marks the longest bar of the histogram has.
const widest = 40

// Ratio is test lines over go lines, to a tenth, and "-" when there is
// no go to be over.
func (dir Dir) Ratio() string {
	if count.None(dir.Code()) {
		return "-"
	}
	return strconv.FormatFloat(
		float64(dir.Tests())/float64(dir.Code()), 'f', 1, 64)
}

// table lays rows out in columns, the first left and the rest right,
// each as wide as its widest cell, two spaces apart.
func table(rows [][]string) string {
	widths := make([]int, len(rows[count.First]))
	for _, row := range rows {
		for at, cell := range row {
			widths[at] = max(widths[at], len(cell))
		}
	}
	var out strings.Builder
	for _, row := range rows {
		var line strings.Builder
		for at, cell := range row {
			if at == count.First {
				fmt.Fprintf(&line, "%-*s", widths[at], cell)
				continue
			}
			fmt.Fprintf(&line, "  %*s", widths[at], cell)
		}
		out.WriteString(strings.TrimRight(line.String(), " ") + "\n")
	}
	return out.String()
}

// dirRow is a directory as the table says it.
func dirRow(dir Dir) []string {
	return []string{dir.Name, strconv.Itoa(dir.Code()),
		strconv.Itoa(dir.Tests()), dir.Ratio(),
		strconv.Itoa(dir.Other()), strconv.Itoa(dir.Files)}
}

// dirRows is the table of directories, with its head and its total.
func (sig Signature) dirRows() [][]string {
	rows := [][]string{{"directory", "go", "test", "ratio", "other",
		"files"}}
	for _, dir := range sig.Dirs {
		rows = append(rows, dirRow(dir))
	}
	return append(rows, dirRow(sig.Total))
}

// languageRows is the table of languages, those with files.
func (sig Signature) languageRows() [][]string {
	rows := [][]string{{"language", "files", "lines"}}
	for lang := range Language(Languages) {
		if count.None(sig.Total.Count[lang]) {
			continue
		}
		rows = append(rows, []string{lang.String(),
			strconv.Itoa(sig.Total.Count[lang]),
			strconv.Itoa(sig.Total.Lines[lang])})
	}
	return rows
}

// largest is the largest of a list of counts, and at least one.
func largest(counts []int) int {
	most := count.One
	for _, n := range counts {
		most = max(most, n)
	}
	return most
}

// bars is the histogram: a line a band, a count and a bar. one mark is
// a package until the longest would pass widest, and then the bars are
// scaled to it, a band with any packages keeping one mark.
func (sig Signature) bars() string {
	most := largest(sig.Spread[:])
	var out strings.Builder
	for band := range Band(Bands) {
		n := sig.Spread[band]
		marks := n
		if most > widest {
			marks = (n*widest + most - count.One) / most
		}
		line := fmt.Sprintf("%-13s %4d  %s", band, n,
			strings.Repeat("#", marks))
		out.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	return out.String()
}

// totals is the last line: what the whole repository holds.
func (sig Signature) totals() string {
	total := sig.Total
	return fmt.Sprintf("lines     go %d, go test %d, everything %d\n"+
		"files     %d\npackages  %d\n", total.Code(), total.Tests(),
		total.Sum(), total.Files, sig.Packages)
}

// Text is the signature as tables for a terminal: plain, aligned, no
// colour. a name longer than its column makes the line longer.
func (sig Signature) Text() string {
	return table(sig.dirRows()) + "\n" +
		table(sig.languageRows()) + "\n" +
		"go tests against go, packages by band\n" + sig.bars() + "\n" +
		sig.totals()
}

// markdownTable is rows as a markdown table, numbers to the right.
func markdownTable(rows [][]string) string {
	var out strings.Builder
	for at, row := range rows {
		out.WriteString("| " + strings.Join(row, " | ") + " |\n")
		if at != count.First {
			continue
		}
		rule := make([]string, len(row))
		for i := range rule {
			rule[i] = "---:"
		}
		rule[count.First] = "---"
		out.WriteString("| " + strings.Join(rule, " | ") + " |\n")
	}
	return out.String()
}

// Markdown is the same content as a markdown file, the first line
// saying where it was taken and that game signature writes it.
func (sig Signature) Markdown() string {
	return "written by `game signature` and committed. taken at " +
		sig.Commit + ".\n\n# signature\n\n## by directory\n\n" +
		markdownTable(sig.dirRows()) + "\n## by language\n\n" +
		markdownTable(sig.languageRows()) +
		"\n## go tests against go\n\npackages by band.\n\n```\n" +
		sig.bars() + "```\n\n## totals\n\n" + sig.totals()
}
