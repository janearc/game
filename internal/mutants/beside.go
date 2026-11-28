package mutants

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// goTimeout is the -timeout go test is given for a bound: the bound,
// or 0, which is no limit at all, when there is none. an unchanged
// suite has none: a suite of a quarter of an hour is not broken, and
// stopping the run stops it.
func goTimeout(bound time.Duration) string {
	if bound > noDuration {
		return bound.String()
	}
	return strconv.Itoa(int(noDuration))
}

// Outside is the options giving digest the digest of what the run
// copied from beside the tree: the directories a replace names that lie
// outside it. a test key made of the tree does not see them.
//
// their bytes decide what the tests do, so a caller adds the digest to
// what it keys a mutant by.
//
// a digest that could not be made, or that is not the same in every
// worker's copy, comes with an error, and the caller must neither file
// nor reuse what the digest would have keyed.
func (asked Options) Outside(digest func(string, error)) Options {
	asked.outside = digest
	return asked
}

// Copied is the options calling after the copies of the tree are made,
// before any suite runs. a caller keys the tree again then, to know
// that what it keyed is what was copied.
func (asked Options) Copied(after func()) Options {
	asked.afterCopy = after
	return asked
}

// copied tells the caller that the tree is copied, and the digest of
// what lies beside it as every worker's copy holds it, which is what
// ran.
func (asked Options) copied(root string, outside []string, workers int) {
	if asked.outside != nil {
		asked.outside(asked.digestBeside(root, outside, workers))
	}
	if asked.afterCopy != nil {
		asked.afterCopy()
	}
}

// digestBeside is the digest of the directories beside the tree in each
// of the workers' copies, which must agree. a tree with nothing beside
// it has the empty digest and no error; a digest that cannot be made,
// or that two copies do not share, is an error.
func (asked Options) digestBeside(root string, outside []string,
	workers int) (string, error) {
	lay, err := layout(root, outside)
	if err != nil {
		return "", err
	}
	if len(lay) <= 1 {
		return "", nil
	}
	digests := make([]string, 0, workers)
	errs := make([]error, 0, workers)
	for worker := range workers {
		var dirs []string
		for _, each := range lay[1:] {
			dirs = append(dirs, filepath.Join(workerOf(asked.world.Dir(),
				worker), each.rel))
		}
		digest, err := DigestOf(dirs)
		digests, errs = append(digests, digest), append(errs, err)
	}
	return agreed(digests, errs)
}

// agreed is the one digest of the workers' copies: an error when any
// could not be made, when one is empty, or when two differ, since then
// the copies are not the same bytes and no key can name what ran.
func agreed(digests []string, errs []error) (string, error) {
	for worker, err := range errs {
		if err != nil {
			return "", fmt.Errorf("digesting what lies beside the "+
				"tree in worker %d's copy: %w", worker, err)
		}
	}
	for worker, digest := range digests {
		if digest == "" {
			return "", fmt.Errorf("the digest of what lies beside the "+
				"tree in worker %d's copy is empty", worker)
		}
		if digest != digests[0] {
			return "", fmt.Errorf("worker %d's copy of what lies "+
				"beside the tree is not worker 0's", worker)
		}
	}
	return digests[0], nil
}

// DigestOf is the digest of everything in the directories: each path
// under them, and what each file holds, or where a link leads. a path
// that moves, a file that changes, and a directory that is added to
// each change it.
func DigestOf(dirs []string) (string, error) {
	sum := sha256.New()
	for at, dir := range dirs {
		sum.Write([]byte(strconv.Itoa(at) + nul))
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry,
			err error) error {
			if err != nil {
				return err
			}
			return digestEntry(sum, dir, path, entry)
		})
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// digestEntry adds one entry of a directory to a digest.
func digestEntry(sum io.Writer, dir, path string, entry fs.DirEntry) error {
	rel, _ := filepath.Rel(dir, path)
	io.WriteString(sum, rel+nul)
	switch {
	case entry.Type()&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		io.WriteString(sum, target+nul)
		return err
	case entry.Type().IsRegular():
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(sum, file)
		io.WriteString(sum, nul)
		return err
	}
	return nil
}

// Modules is the directories under root holding a go.mod, from the
// root, as the run walks them.
func Modules(root string) ([]string, error) {
	return modules(root)
}
