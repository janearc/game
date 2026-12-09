package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/repo"
)

// readyInspector reuses facts about immutable commit trees during one view.
// Working-tree attributes are intentionally checked afresh on every merge.
type readyInspector struct {
	here   repo.Repo
	git    func(...string) (string, error)
	batch  func(string, ...string) (string, error)
	trees  map[string]string
	diffs  map[readyDiff]readyPaths
	merges map[string]string
}

type readyDiff struct{ from, to string }
type readyPaths struct {
	paths  string
	failed bool
}

// newReadyInspector returns an inspector of merges into the repository here.
// Its Git runs in the scratch directory, and its caches start empty.
func newReadyInspector(here repo.Repo, scratch string) *readyInspector {
	return &readyInspector{here: here,
		git: func(args ...string) (string, error) {
			return readyGit(scratch, args...)
		},
		batch: func(input string, args ...string) (string, error) {
			return readyBatchGit(scratch, input, args...)
		},
		trees: make(map[string]string), diffs: make(map[readyDiff]readyPaths)}
}

// Drain all of Git's output while retaining at most 16 MiB. A large batch can
// otherwise consume far more memory than individual merge previews.
type readyBatchOutput struct {
	buf      bytes.Buffer
	exceeded bool
}

// Write keeps output up to the limit and drops the rest, setting exceeded. It
// always reports all of data as written, so Git never blocks on a full pipe.
func (out *readyBatchOutput) Write(data []byte) (int, error) {
	const limit = 16 << 20
	size := len(data)
	remaining := limit - out.buf.Len()
	if len(data) > remaining {
		out.exceeded = true
		data = data[:remaining]
	}
	_, _ = out.buf.Write(data)
	return size, nil
}

// readyBatchGit runs one Git command in dir with input on its standard input
// and returns its output. It fails when the output passed the limit that
// readyBatchOutput keeps.
func readyBatchGit(dir, input string, args ...string) (string, error) {
	cmd := readyCommand(dir, input, args...)
	var out readyBatchOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	if out.exceeded {
		return "", errors.New("merge preview batch output exceeded limit")
	}
	return out.buf.String(), nil
}

// prepare lets Git share its object cache across merges. If Git is older or
// any result is incomplete, the ordinary one-merge path remains authoritative.
// Safety checks still run separately before each prepared result is used.
func (check *readyInspector) prepare(base string, tips []string) {
	if len(tips) < 2 || !readyObjectID(base, len(base)) {
		return
	}
	var input strings.Builder
	for _, tip := range tips {
		if !readyObjectID(tip, len(base)) {
			return
		}
		input.WriteString(base + " " + tip + "\n")
	}
	out, err := check.batch(input.String(), "merge-tree", "--stdin",
		"--allow-unrelated-histories", "--name-only", "--no-messages", "-z")
	if err != nil {
		return
	}
	if results, ok := readyBatchResults(out, tips, len(base)); ok {
		check.merges = results
	}
}

// readyObjectID reports whether value is a lower-case hex object ID of size
// characters, which is 40 for SHA-1 or 64 for SHA-256.
func readyObjectID(value string, size int) bool {
	if (size != 40 && size != 64) || len(value) != size ||
		value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// readyBatchResults rejects incomplete, ambiguous or unexpected output as a
// whole; the ordinary path then checks each merge independently.
func readyBatchResults(out string, tips []string,
	size int) (map[string]string, bool) {
	fields := strings.Split(out, "\x00")
	result := make(map[string]string, len(tips))
	at := 0
	for _, tip := range tips {
		if at+2 >= len(fields) || !readyObjectID(fields[at+1], size) {
			return nil, false
		}
		status := fields[at]
		at += 2
		var paths []string
		for at < len(fields) && fields[at] != "" {
			paths = append(paths, strconv.Quote(fields[at]))
			at++
		}
		if at >= len(fields) {
			return nil, false
		}
		at++
		switch {
		case status == "1" && len(paths) == 0:
			result[tip] = "clean"
		case status == "0" && len(paths) > 0:
			result[tip] = "conflict: " + strings.Join(paths, ", ")
		case status == "0":
			result[tip] = "unknown: merge could not be predicted"
		default:
			return nil, false
		}
	}
	return result, at == len(fields)-1 && fields[at] == ""
}

// treeAttributes returns a refusal or nothing; commit object IDs are immutable.
func (check *readyInspector) treeAttributes(rev string) string {
	if result, found := check.trees[rev]; found {
		return result
	}
	listing, err := check.git("ls-tree", "-r", "--name-only", "-z", rev)
	result := ""
	if err != nil {
		result = "unknown: cannot inspect tree attributes"
	} else {
		for _, path := range strings.Split(listing, "\x00") {
			if path == ".gitattributes" ||
				strings.HasSuffix(path, "/.gitattributes") {
				result = "unknown: committed attributes may change the merge"
				break
			}
		}
	}
	check.trees[rev] = result
	return result
}

// changedPaths caches the shared base diff, never working-tree state. Tip
// diffs are not retained: each tip is checked once and may be very large.
func (check *readyInspector) changedPaths(from, to string,
	shared bool) (string, bool) {
	pair := readyDiff{from: from, to: to}
	if shared {
		if result, found := check.diffs[pair]; found {
			return result.paths, result.failed
		}
	}
	paths, err := check.git("diff", "--no-ext-diff", "--no-textconv",
		"--no-renames", "--name-only", "-z", from, to)
	if shared {
		check.diffs[pair] = readyPaths{paths: paths, failed: err != nil}
	}
	return paths, err != nil
}

// workingAttributes looks for a .gitattributes file in the working tree, in
// the directory of each path in paths (a NUL-separated list) and in each
// parent up to the top. A directory found clear is recorded in checked. It
// returns a reason when it finds one or cannot look, and "" otherwise.
func (check *readyInspector) workingAttributes(paths string,
	checked map[string]bool) string {
	for _, path := range strings.Split(paths, "\x00") {
		if path == "" {
			continue
		}
		dir := filepath.Dir(path)
		for {
			if checked[dir] {
				break
			}
			attr := filepath.Join(check.here.Dir(), dir, ".gitattributes")
			if _, err := os.Lstat(attr); err == nil {
				return "unknown: working-tree attributes may change the merge"
			} else if !os.IsNotExist(err) {
				return "unknown: cannot inspect working-tree attributes"
			}
			checked[dir] = true
			if dir == "." {
				break
			}
			next := filepath.Dir(dir)
			if next == dir {
				return "unknown: invalid path in tree"
			}
			dir = next
		}
	}
	return ""
}

// merge predicts what merging tip into base would do. It returns "clean",
// "conflict: " with the quoted conflicting paths, or "unknown: " with a
// reason. Attributes in either tree or in the working tree make it unknown,
// because they can change the merge.
func (check *readyInspector) merge(base, tip string) string {
	ancestor, err := check.git("merge-base", "--all", base, tip)
	if err != nil || ancestor == "" {
		return "unknown: no complete common history"
	}
	parents := strings.Fields(ancestor)
	for _, rev := range append([]string{base, tip}, parents...) {
		if reason := check.treeAttributes(rev); reason != "" {
			return reason
		}
	}
	// Directories recur across changed paths. Only reuse these checks within
	// this preview: the working tree may change before the next branch.
	checked := make(map[string]bool)
	for _, parent := range parents {
		for _, rev := range []string{base, tip} {
			paths, failed := check.changedPaths(parent, rev, rev == base)
			if failed {
				return "unknown: cannot inspect changed paths"
			}
			if reason := check.workingAttributes(paths, checked); reason != "" {
				return reason
			}
		}
	}
	if result, found := check.merges[tip]; found {
		return result
	}
	out, err := check.git("merge-tree",
		"--write-tree", "--name-only", "-z", base, tip)
	if err == nil {
		return "clean"
	}
	fields := strings.Split(out, "\x00")
	exit, exited := err.(*exec.ExitError)
	if exited && exit.ExitCode() == 1 && len(fields) > 2 &&
		len(fields[0]) == len(base) && fields[1] != "" {
		var paths []string
		for _, path := range fields[1:] {
			if path == "" {
				break
			}
			paths = append(paths, strconv.Quote(path))
		}
		return "conflict: " + strings.Join(paths, ", ")
	}
	return "unknown: merge could not be predicted"
}
