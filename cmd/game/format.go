package main

// check's gofmt: the Go files the search for modules would read, and
// no others, so a tree git ignores is neither read nor rewritten.

import (
	"strings"

	"github.com/janearc/game/internal/modules"
)

// argumentBudget is the most bytes of file names one gofmt is given,
// with a space between each: far under the smallest argument limit of
// the systems go runs on, which is 128 KiB.
const argumentBudget = 32 << 10

// gofmtWords are the words check gives gofmt before the files: list
// what it formats, and write each back.
var gofmtWords = []string{"-l", "-w"}

// formatGo runs gofmt over the Go files under dir the search for
// modules would read, in batches under argumentBudget, and is what it
// said: a file it formatted a line. a tree of none runs no gofmt. a
// batch that fails ends it, with what was said so far.
func formatGo(dir, gofmt string, command runner) (string, error) {
	files, err := modules.GoFiles(dir)
	if err != nil {
		return "", err
	}
	var said []string
	for _, batch := range formatBatches(files, argumentBudget) {
		words := append(append([]string{}, gofmtWords...), batch...)
		out, err := command(dir, gofmt, words...)
		if strings.TrimSpace(out) != "" {
			said = append(said, strings.TrimSpace(out))
		}
		if err != nil {
			return strings.Join(said, "\n"), err
		}
	}
	return strings.Join(said, "\n"), nil
}

// formatBatches is the files in order, in batches whose names, with a
// space between each, fit in budget. a file longer than the budget is
// a batch alone.
func formatBatches(files []string, budget int) [][]string {
	var batches [][]string
	var batch []string
	used := 0
	for _, file := range files {
		needs := len(file)
		if len(batch) > 0 {
			needs += len(" ")
		}
		if len(batch) > 0 && used+needs > budget {
			batches = append(batches, batch)
			batch, used, needs = nil, 0, len(file)
		}
		batch = append(batch, file)
		used += needs
	}
	if len(batch) > 0 {
		batches = append(batches, batch)
	}
	return batches
}
