package signature

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
)

// Analysis is where the markdown is written, under the repository.
const Analysis = config.Game5 + "/metrics/analysis.md"

// noCommit is what a repository with no commit is taken at.
const noCommit = "no-commit"

// Measure counts the files git tracks in the repository, reading them
// through an os.Root on it, and says which commit that was. a tracked
// file that is gone, or is not a plain file, is skipped. the analysis
// file is not counted, and does not make the tree dirty.
func Measure(here repo.Repo) (Signature, error) {
	root, err := os.OpenRoot(here.Dir())
	if err != nil {
		return Signature{}, err
	}
	defer root.Close()
	listed, err := here.Raw("ls-files", "-z")
	if err != nil {
		return Signature{}, err
	}
	var files []File
	for _, name := range strings.Split(listed, "\x00") {
		if name == "" || name == Analysis {
			continue
		}
		file, ok, err := read(root, name)
		if err != nil {
			return Signature{}, err
		}
		if ok {
			files = append(files, file)
		}
	}
	sig := Build(files)
	sig.Commit, err = taken(here)
	return sig, err
}

// read is the file as counted, and false for one that is not there or
// is not a plain file.
func read(root *os.Root, name string) (File, bool, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, false, nil
	}
	if err == nil && !info.Mode().IsRegular() {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	body, err := root.ReadFile(name)
	if err != nil {
		return File{}, false, err
	}
	lines, binary := Lines(body)
	return File{Path: name, Lines: lines, Binary: binary}, true, nil
}

// taken is the short hash of HEAD, with -dirty when anything but the
// analysis file differs from it.
func taken(here repo.Repo) (string, error) {
	head, err := here.Git("rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		head = noCommit
	} else {
		head = repo.Short(strings.TrimSpace(head))
	}
	changes, err := here.Git("status", "--porcelain", "--",
		".", ":(exclude)"+Analysis)
	if err != nil {
		return "", err
	}
	if changes != "" {
		head += "-dirty"
	}
	return head, nil
}

// Write files the markdown at Analysis, through an os.Root on the
// repository, and nowhere else.
func Write(here repo.Repo, sig Signature) error {
	root, err := os.OpenRoot(here.Dir())
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(path.Dir(Analysis), 0o755); err != nil {
		return fmt.Errorf("signature: %w", err)
	}
	err = root.WriteFile(Analysis, []byte(sig.Markdown()), 0o644)
	if err != nil {
		return fmt.Errorf("signature: %w", err)
	}
	return nil
}
