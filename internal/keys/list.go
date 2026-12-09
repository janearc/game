package keys

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Mod is the part of go list's Module that is read.
type Mod struct {
	Path, Version, Dir string
	Main               bool
	Replace            *Mod
}

// Package is the part of go list's json this package reads.
type Package struct {
	ImportPath string
	ForTest    string
	DepOnly    bool
	Dir        string
	Deps       []string
	Module     *Mod

	GoFiles, CgoFiles, CFiles, CXXFiles, MFiles     []string
	HFiles, FFiles, SFiles, SwigFiles, SwigCXXFiles []string
	SysoFiles, TestGoFiles, XTestGoFiles            []string

	EmbedFiles, TestEmbedFiles, XTestEmbedFiles []string
	TestImports, XTestImports                   []string
}

// Lister asks go what the module's packages are and link.
type Lister interface {
	// List is go list's packages, test variants and dependencies
	// among them.
	List(dir string) ([]Package, error)
	// GoVersion is the version go env gives.
	GoVersion(dir string) (string, error)
	// Settings is what go env gives for each build setting, by name:
	// the flags, the system, the architecture, cgo, the experiments
	// and the level of each architecture, as go env names them.
	Settings(dir string) (map[string]string, error)
}

// Run starts a program in dir and gives back what it printed: game's
// runner, or a test's recording of one.
type Run func(dir, name string, args ...string) (string, error)

// through is a Lister that starts go by its Run.
type through struct{ run Run }

// Go is the go command on the path.
func Go() Lister { return native{through{run: execute}} }

// native streams the package graph; the small go env replies use the usual
// runner.
type native struct{ through }

// List streams the package graph of dir and decodes each package.
func (native) List(dir string) ([]Package, error) {
	cmd := exec.Command("go", "list", "-deps", "-test", fields, "./...")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pkgs, decodeErr := decode(out)
	if decodeErr != nil {
		// Drain the rest before Wait so a producer writing more data can finish.
		_, _ = io.Copy(io.Discard, out)
	}
	if err := cmd.Wait(); err != nil {
		failure := fmt.Errorf("go list: %w: %s", err,
			strings.TrimSpace(stderr.String()))
		return nil, errors.Join(decodeErr, failure)
	}
	return pkgs, decodeErr
}

// Through is a Lister that asks go by run, as game's check runs go.
func Through(run Run) Lister { return through{run: run} }

// settingNames are the build settings go is asked for, in the order go
// env is given them. They decide which files go compiles and how. The
// last nine are the level of each architecture; go uses the one of the
// architecture it builds for, and an empty one is an empty line.
var settingNames = []string{
	"GOFLAGS", "GOOS", "GOARCH", "CGO_ENABLED", "GOEXPERIMENT",
	"GO386", "GOAMD64", "GOARM", "GOARM64", "GOMIPS", "GOMIPS64",
	"GOPPC64", "GORISCV64", "GOWASM",
}

// fields are the parts of go list's json that are read.
const fields = "-json=ImportPath,ForTest,DepOnly,Dir,Deps,Module," +
	"GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,FFiles,SFiles," +
	"SwigFiles,SwigCXXFiles,SysoFiles,TestGoFiles,XTestGoFiles," +
	"EmbedFiles,TestEmbedFiles,XTestEmbedFiles,TestImports,XTestImports"

// execute starts a program in dir with this process's environment and
// nothing more.
func execute(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name,
			strings.Join(args, " "), err,
			strings.TrimSpace(stderr.String()))
	}
	return out.String(), nil
}

// List runs go list -deps -test -json ./... and reads what it prints.
func (asked through) List(dir string) ([]Package, error) {
	out, err := asked.run(dir, "go", "list", "-deps", "-test", fields,
		"./...")
	if err != nil {
		return nil, err
	}
	return decode(strings.NewReader(out))
}

// decode reads the packages go list printed, one json object each.
func decode(in io.Reader) ([]Package, error) {
	var pkgs []Package
	dec := json.NewDecoder(in)
	for {
		var pkg Package
		err := dec.Decode(&pkg)
		if errors.Is(err, io.EOF) {
			return pkgs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("go list json: %w", err)
		}
		pkgs = append(pkgs, pkg)
	}
}

// GoVersion asks go env for the version.
func (asked through) GoVersion(dir string) (string, error) {
	out, err := asked.run(dir, "go", "env", "GOVERSION")
	return strings.TrimSpace(out), err
}

// Settings asks go env for the build settings, all in one call, and
// reads one line of answer for each. An answer of any other length is
// refused: a setting taken for another would be a wrong key.
func (asked through) Settings(dir string) (map[string]string, error) {
	args := append([]string{"env"}, settingNames...)
	out, err := asked.run(dir, "go", args...)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(settingNames) {
		return nil, fmt.Errorf("go env %s: %d lines, want %d",
			strings.Join(settingNames, " "), len(lines),
			len(settingNames))
	}
	got := map[string]string{}
	for i, name := range settingNames {
		got[name] = lines[i]
	}
	return got, nil
}
