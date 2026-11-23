// Package contain makes the world a mutant's tests run in. A mutant is
// broken code running with the permissions of whoever started the run.
// So the world it sees is written out by game, not taken from the
// caller's shell.
//
// That is a home folder, a temporary folder and a build cache of the
// run's own, and a handful of variables.
//
// It contains the paths a mutant reaches by default. It does not stop
// code that names a path outright; the docs say what does.
package contain

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/janearc/game/internal/count"
)

// Lead is how the name of every run's own folder begins, defined here.
// The lanes clear a dead run's folder only when its name begins so.
const Lead = "game-mutants-"

// the folders the run makes inside its own, and the modes of what it
// writes there, defined here.
const (
	folderMode = 0o755 // defined here: the owner writes, everyone reads
	fileMode   = 0o644 // defined here: the owner writes, everyone reads
	homeName   = "home"
	tmpName    = "tmp"
	cacheName  = "gocache"
	gitconfig  = ".gitconfig"
)

// gitSettings is the run's .gitconfig: who commits, and the branch a new
// repository starts on.
//
// The name is no person: a repository a test makes has to commit, and it
// must not do so as whoever started the run. .invalid is the top-level
// name RFC 2606 sets aside so that no address under it is real.
//
// The branch is main because the system's git settings are hidden from
// the workers, and on a mac they are where main is set: without it a
// test's repository starts on master where the caller's starts on main.
const gitSettings = "[user]\n\tname = game mutants\n" +
	"\temail = mutants@example.invalid\n" +
	"[init]\n\tdefaultBranch = main\n"

// Go is where the caller's go keeps what it downloaded, and where it
// downloads from. The workers need the real answers.
//
// A variable the caller did not set still has a default, and a setting
// made with `go env -w` lives in a file under the caller's home. A worker
// given neither would look in its own home and fetch from go's proxy.
type Go struct {
	modCache string
	path     string
	// carried is each of goCarried with the caller's value, in order,
	// empty where the caller's go has none.
	carried []string
}

// goCarried is what go is asked for besides the two paths, defined by go
// help environment: how it fetches and checks modules, and which go runs.
//
// The toolchain is the caller's because a go.mod may ask for a newer go
// than the one on PATH, and the caller's go switches to it where a go
// held to PATH's fails the module's tests.
var goCarried = []string{"GOPROXY", "GOSUMDB", "GOPRIVATE", "GONOSUMDB",
	"GONOPROXY", "GOINSECURE", "GOTOOLCHAIN"}

// Locate asks go where the caller's modules are, how it fetches them and
// which go it runs. go env prints a line a name, empty for one with no
// value.
//
// The caller's environment is what go is asked in, because it is the
// caller's answer that is wanted, defaults and `go env -w` included.
func Locate(caller []string) (*Go, error) {
	names := append([]string{"env", "GOMODCACHE", "GOPATH"}, goCarried...)
	cmd := exec.Command("go", names...)
	cmd.Env = append(caller, "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go env: %w", err)
	}
	text := strings.TrimSuffix(string(out), "\n")
	lines := strings.Split(text, "\n")
	settings := len(goCarried)
	asked := count.Next(count.Next(settings))
	if len(lines) != asked || lines[count.First] == "" {
		return nil, fmt.Errorf("go env gave %d lines, not the module "+
			"cache, the go path and %d settings", len(lines),
			settings)
	}
	carried := lines[count.Next(count.One):]
	return &Go{modCache: lines[count.First], path: lines[count.One],
		carried: carried}, nil
}

// World is the folder of one run and the environment its workers are
// given. The run owns the folder and removes it with Remove.
type World struct {
	dir   string
	root  *os.Root
	where *Go
	path  string
	// procs is the `GOMAXPROCS` the workers are given, empty for none.
	procs string
}

// Files is what laying a world's folders needs of the disk.
type Files interface {
	Mkdir(string, fs.FileMode) error
	WriteFile(string, []byte, fs.FileMode) error
}

// Disk is the files of this machine.
func Disk() Files {
	return disk{}
}

// disk is the files of this machine.
type disk struct{}

// Mkdir makes one folder.
func (disk) Mkdir(path string, mode fs.FileMode) error {
	return os.Mkdir(path, mode)
}

// WriteFile writes one file.
func (disk) WriteFile(path string, body []byte, mode fs.FileMode) error {
	return os.WriteFile(path, body, mode)
}

// Make is a world in a folder of its own inside place, which it makes if
// it is not there, its folders laid on files. Only the caller's PATH is
// kept from caller, so go, git and nice are found.
//
// Its home holds a .gitconfig and its cache is empty. A world whose
// folders were not laid is removed.
func Make(
	files Files, place string, caller []string, where *Go,
) (*World, error) {
	if place != "" {
		if err := os.MkdirAll(place, folderMode); err != nil {
			return nil, fmt.Errorf("making the place for runs: %w",
				err)
		}
	}
	dir, err := os.MkdirTemp(place, Lead)
	if err != nil {
		return nil, fmt.Errorf("making the run's own folder: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.Join(
			fmt.Errorf("opening the run's own folder: %w", err),
			os.RemoveAll(dir))
	}
	made := &World{dir: dir, root: root, where: where, path: pathOf(caller)}
	if err := made.lay(files); err != nil {
		return nil, errors.Join(err, made.abandon())
	}
	return made, nil
}

// abandon removes a world no one holds. A Remove that fails leaves the
// world's root open, so a holder can try again; no one is left to try
// here, so the root is closed with the failure.
func (world *World) abandon() error {
	err := world.Remove()
	if err != nil && world.root != nil {
		err = errors.Join(err, world.root.Close())
		world.root = nil
	}
	return err
}

// lay makes the folders of the world and writes the .gitconfig.
func (world *World) lay(files Files) error {
	for _, folder := range []string{world.Home(), world.Tmp(),
		world.Cache()} {
		if err := files.Mkdir(folder, folderMode); err != nil {
			return err
		}
	}
	config := filepath.Join(world.Home(), gitconfig)
	body := []byte(gitSettings)
	if err := files.WriteFile(config, body, fileMode); err != nil {
		return err
	}
	for _, under := range telemetryHomes {
		if err := world.quiet(files, under); err != nil {
			return err
		}
	}
	return nil
}

// telemetryHomes is where go looks for its telemetry mode under a home:
// the user config folder, as macOS and then Linux put it. defined by
// os.UserConfigDir and go help telemetry. Both are written, so the run's
// home is quiet on either.
var telemetryHomes = [][]string{
	{"Library", "Application Support", "go", "telemetry"},
	{".config", "go", "telemetry"},
}

// quiet makes the telemetry folder under the home and turns telemetry
// off there. Left on, go writes its counters into the run's home, and a
// helper go starts can write there after the run has removed it.
func (world *World) quiet(files Files, under []string) error {
	folder := world.Home()
	for _, part := range under {
		folder = filepath.Join(folder, part)
		if err := files.Mkdir(folder, folderMode); err != nil {
			return err
		}
	}
	mode := filepath.Join(folder, "mode")
	return files.WriteFile(mode, []byte("off"), fileMode)
}

// pathOf is the caller's PATH. When the list holds more than one the last
// is the one a process gets, as exec reads them. It is empty when the
// caller has none.
func pathOf(caller []string) string {
	var path string
	for _, each := range caller {
		if value, found := strings.CutPrefix(each, "PATH="); found {
			path = value
		}
	}
	return path
}

// Dir is the run's folder. The copies of the tree are made in it.
func (world *World) Dir() string { return world.dir }

// Hold gives every worker this `GOMAXPROCS`, so the go and the test
// binaries they start use no more processors than the user allows. Empty
// gives none, as a world that was never held.
func (world *World) Hold(procs string) { world.procs = procs }

// Home is the HOME the workers are given.
func (world *World) Home() string {
	return filepath.Join(world.dir, homeName)
}

// Tmp is the `TMPDIR` for what the run does outside a worker's tree.
func (world *World) Tmp() string {
	return filepath.Join(world.dir, tmpName)
}

// Cache is the `GOCACHE` every worker shares.
func (world *World) Cache() string {
	return filepath.Join(world.dir, cacheName)
}

// Env is the whole environment of a go command run in the world, with
// the given `TMPDIR`. Nothing from the caller's shell is in it but PATH,
// and the caller's go's own answers for where modules are, how they are
// fetched and which go runs. A setting with no value is left out.
//
// `GOFLAGS` is empty: go then builds a module with a vendor folder from
// it, and any other without changing go.mod. The caller's flags are not
// carried.
func (world *World) Env(tmp string) []string {
	env := []string{
		"HOME=" + world.Home(),
		"TMPDIR=" + tmp,
		"GOCACHE=" + world.Cache(),
		"GOMODCACHE=" + world.where.modCache,
		"GOPATH=" + world.where.path,
		"GOFLAGS=",
		"GOWORK=off",
		"GIT_CONFIG_NOSYSTEM=1",
	}
	for at, value := range world.where.carried {
		if value != "" {
			env = append(env, goCarried[at]+"="+value)
		}
	}
	if world.path != "" {
		env = append(env, "PATH="+world.path)
	}
	if world.procs != "" {
		env = append(env, "GOMAXPROCS="+world.procs)
	}
	return env
}

// Remove takes the run's folder away, the cache with it.
//
// A test may leave a folder in it that it made read-only, when the test
// is ended before it can give the folder its mode back. Every folder in
// the run's own is first given back to its owner, so none is left.
//
// A Remove that fails leaves the root open, so it can be called again
// once what stopped it is cleared.
func (world *World) Remove() error {
	if world.root == nil {
		return nil
	}
	if err := world.sameDirectory(); errors.Is(err, fs.ErrNotExist) {
		err = world.root.Close()
		world.root = nil
		return err
	} else if err != nil {
		return err
	}
	opened := fs.WalkDir(world.root.FS(), ".", world.ownersAgain)
	emptied := world.empty()
	if emptied != nil {
		return errors.Join(opened, emptied)
	}
	// Only the now-empty name is removed by path. If it is rebound, Remove
	// never recursively deletes the replacement's contents.
	if err := world.sameDirectory(); err != nil {
		return errors.Join(opened, err)
	}
	removed := os.Remove(world.dir)
	if removed != nil {
		return errors.Join(opened, removed)
	}
	closed := world.root.Close()
	world.root = nil
	return errors.Join(opened, closed)
}

// sameDirectory refuses a replacement for the name made by MkdirTemp.
func (world *World) sameDirectory() error {
	named, err := os.Lstat(world.dir)
	if err != nil {
		return err
	}
	anchored, err := world.root.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(named, anchored) {
		return fmt.Errorf("the run's folder changed while it was in use: %s",
			world.dir)
	}
	return nil
}

// empty removes children through the pinned root, not a rebindable path.
func (world *World) empty() error {
	folder, err := world.root.Open(".")
	if err != nil {
		return err
	}
	entries, readErr := folder.ReadDir(-1)
	err = errors.Join(readErr, folder.Close())
	if err != nil {
		return err
	}
	for _, entry := range entries {
		err = errors.Join(err, world.root.RemoveAll(entry.Name()))
	}
	return err
}

// ownersAgain opens each directory inside the pinned root and changes its
// mode through the open file, so a swapped symlink cannot redirect chmod.
func (world *World) ownersAgain(path string, entry fs.DirEntry,
	err error) error {
	if err != nil || !entry.IsDir() {
		return err
	}
	folder, err := world.root.Open(path)
	if err != nil {
		return err
	}
	info, err := folder.Stat()
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s stopped being a directory", path)
	}
	if err == nil {
		err = folder.Chmod(ownerAll)
	}
	return errors.Join(err, folder.Close())
}

// ownerAll is a folder its owner may read, write and enter, defined by
// stat.h.
const ownerAll = 0o700
