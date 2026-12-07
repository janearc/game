package mutants

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
)

// copyTree copies the repository into dir, leaving out .git and bin at the
// root and keeping each file's permissions. symbolic links are not copied.
// The copy stops at the next entry once ctx is cancelled.
func copyTree(ctx context.Context, root, dir string) error {
	copying := copying{ctx: ctx, root: root, dir: dir}
	return filepath.WalkDir(root, copying.visit)
}

// copying is a copy of the tree at root into dir.
type copying struct {
	ctx       context.Context
	root, dir string
}

// folderMode is the mode a copied directory is made with: the owner
// writes, everyone reads and enters, defined as 0755 in sys/stat.h's
// bits.
const folderMode = 0o755

// visit copies one entry: a directory is made, a regular file is
// written with its permissions, and anything else is left.
func (copy copying) visit(path string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if err := copy.ctx.Err(); err != nil {
		return err
	}
	// the path is under the root the walk began at, so there is a way
	// from one to the other
	rel, _ := filepath.Rel(copy.root, path)
	to := filepath.Join(copy.dir, rel)
	if entry.IsDir() {
		atRoot := filepath.Dir(path) == copy.root
		if atRoot && (entry.Name() == ".git" || entry.Name() == "bin") {
			return filepath.SkipDir
		}
		return os.MkdirAll(to, folderMode)
	}
	if !entry.Type().IsRegular() {
		return nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// a file just read has a mode; if it is gone it keeps the owner's
	perm := os.FileMode(ownerWrites)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return os.WriteFile(to, content, perm)
}

// openWorld is the options with the run's folder made, in the place they
// name, and the environment the run's go commands are given. The
// caller's go is asked where its modules are. A variable the caller left
// unset has a default, and the workers need the path.
//
// The run says what its workers can reach as its first words.
func openWorld(opts Options) (Options, error) {
	caller := os.Environ()
	where, err := contain.Locate(caller)
	if err != nil {
		return opts, fmt.Errorf("finding the module cache: %w", err)
	}
	disk := contain.Disk()
	opts.world, err = contain.Make(disk, opts.place, caller, where)
	if err != nil {
		return opts, fmt.Errorf("making the run's folders: %w", err)
	}
	opts.world.Hold(opts.procs)
	opts.house(opts.world.Dir())
	tellWorld(opts)
	return opts, nil
}

// tellWorld says what the workers can reach.
func tellWorld(opts Options) {
	held := ""
	if opts.procs != "" {
		held = "; GOMAXPROCS is " + opts.procs
	}
	opts.say(
		"environment: cleared, the workers keep PATH and go's own "+
			"module paths, fetch settings and toolchain; "+
			"HOME is %s, TMPDIR is a folder of each go test's own "+
			"inside %s, GOCACHE is %s; all go with the run%s",
		opts.world.Home(), opts.world.Dir(), opts.world.Cache(), held,
	)
}

// beside is the directories outside root that the modules' go.mod files
// replace a module with by a relative path, as a stack's members name
// each other: ../puzzlemouth. a worker's tree needs them where go looks.
//
// one that holds the whole tree is refused rather than copied, and so is
// one whose directory is not there. env is the environment go mod edit is
// run in.
func beside(root string, modules, env []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	for _, module := range modules {
		dir := filepath.Join(root, module)
		replaced, err := replaces(dir, env)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", module, err)
		}
		for _, path := range replaced {
			at := filepath.Join(dir, path)
			here := within(root, at)
			if filepath.IsAbs(path) || here || seen[at] {
				continue
			}
			if err := copyable(real, at); err != nil {
				return nil, fmt.Errorf("%s: go.mod replaces a "+
					"module with %s, %w", module, path, err)
			}
			seen[at] = true
			out = append(out, at)
		}
	}
	return out, nil
}

// copyable is why the directory at, which a go.mod replaces a module
// with, cannot be copied beside the tree at real, or nil. a link is
// followed first, as the copy follows it, so one that leads to the tree
// or above it is refused as the tree itself is.
func copyable(real, at string) error {
	led, err := filepath.EvalSymlinks(at)
	if err != nil {
		return fmt.Errorf("which is not there: %v", err)
	}
	if within(led, real) {
		return errors.New("which holds the tree")
	}
	return nil
}

// replaces is the directories a module's go.mod replaces modules with, as
// go mod edit reads it, in the environment given.
func replaces(dir string, env []string) ([]string, error) {
	cmd := exec.Command("go", "mod", "edit", "-json")
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		said := err.Error()
		if errors.As(err, &exit) {
			said = firstLine(exit.Stderr, err)
		}
		return nil, errors.New("go mod edit: " + said)
	}
	var mod struct {
		Replace []struct {
			New struct{ Path, Version string }
		}
	}
	if err := json.Unmarshal(out, &mod); err != nil {
		return nil, fmt.Errorf("go mod edit: %w", err)
	}
	var dirs []string
	for _, each := range mod.Replace {
		// a replacement with a version is a module, not a directory
		if each.New.Version == "" {
			dirs = append(dirs, each.New.Path)
		}
	}
	return dirs, nil
}

// within is whether path is dir or under it. both are absolute and clean.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// laid is a directory to copy into each worker's folder: where its links
// lead, and where it lies from the nearest folder holding all of them.
type laid struct {
	from, rel string
}

// layout is root first and then each directory beside it, each with
// where it is copied from and to. The nearest folder holding root and
// everything beside it is where the layout is measured from.
func layout(root string, outside []string) ([]laid, error) {
	common := root
	for _, dir := range outside {
		for !within(common, dir) {
			common = filepath.Dir(common)
		}
	}
	var out []laid
	for _, dir := range append([]string{root}, outside...) {
		from, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, err
		}
		// the common folder holds the directory, so there is a way
		// from one to the other
		rel, _ := filepath.Rel(common, dir)
		out = append(out, laid{from: from, rel: rel})
	}
	return out, nil
}

// workerOf is the folder of the nth worker's copies in the run's folder.
func workerOf(temp string, nth int) string {
	return filepath.Join(temp, fmt.Sprintf("worker%d", nth))
}

// copyTrees makes one tree per worker in the run's folder, with each
// directory in outside laid beside it as it lies beside root, so a
// relative replace finds it. The trees returned are root's copies. The
// run removes the folder.
//
// A copy that fails takes the workers made so far with it, so a report
// is not settled beside half a copy.
func copyTrees(ctx context.Context, root string, outside []string,
	workers int, temp string) ([]string, error) {
	lay, err := layout(root, outside)
	if err != nil {
		return nil, err
	}
	trees := make([]string, max(count.One, workers))
	for i := range trees {
		worker := workerOf(temp, i)
		trees[i] = filepath.Join(worker, lay[count.First].rel)
		err := copyWorker(ctx, worker, lay)
		if err == nil {
			err = os.MkdirAll(scratchOf(trees[i]), folderMode)
		}
		if err != nil {
			cleanup := removeCopies(trees[:i+count.One], os.RemoveAll)
			for made := range trees[:i+count.One] {
				worker := workerOf(temp, made)
				if gone := os.RemoveAll(worker); gone != nil {
					cleanup = errors.Join(cleanup,
						fmt.Errorf("remove %s: %w", worker, gone))
				}
			}
			if cleanup != nil {
				return nil, errors.Join(err, copyCleanupFailure{cleanup})
			}
			return nil, err
		}
	}
	return trees, nil
}

// copyCleanupFailure keeps cleanup trouble distinguishable on cancellation.
type copyCleanupFailure struct{ err error }

// Error describes the cleanup failure.
func (failed copyCleanupFailure) Error() string { return failed.err.Error() }

// Unwrap gives the underlying cleanup failure.
func (failed copyCleanupFailure) Unwrap() error { return failed.err }

// removeCopies removes every partial tree and its scratch, reporting any
// that remain rather than hiding cleanup failures behind the copy error.
func removeCopies(trees []string, remove func(string) error) error {
	var trouble error
	for _, tree := range trees {
		for _, path := range []string{tree, scratchOf(tree)} {
			if err := remove(path); err != nil {
				trouble = errors.Join(trouble,
					fmt.Errorf("remove %s: %w", path, err))
			}
		}
	}
	return trouble
}

// copyWorker copies each directory of the layout into the worker's
// folder.
func copyWorker(ctx context.Context, worker string, lay []laid) error {
	for _, each := range lay {
		err := copyTree(ctx, each.from, filepath.Join(worker, each.rel))
		if err != nil {
			return err
		}
	}
	return nil
}

// scratchOf is the worker's temp folder: a folder beside its tree, inside
// the folder of the run's copies. Each go test is given a folder of its
// own in it, removed when that go test returns; anything left past that
// goes with the copies.
//
// It's beside the tree and not in it, so no mutant sees it.
func scratchOf(tree string) string {
	return filepath.Join(filepath.Dir(tree), "tmp-"+filepath.Base(tree))
}
