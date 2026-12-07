package mutants

import (
	"errors"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/contain"
)

// skipped is whether the search for modules passes over a directory, as go
// does, and over vendored trees and bin at the root.
func skipped(root, path, name string) bool {
	switch name {
	case ".git", "testdata", "vendor", "node_modules":
		return true
	case "bin":
		return filepath.Dir(path) == root
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// modules is the directories under root holding a go.mod, from the root.
func modules(root string) ([]string, error) {
	finding := &finding{root: root}
	return finding.out, filepath.WalkDir(root, finding.visit)
}

// finding is a walk of a tree for its modules, and the ones found so
// far, from the root.
type finding struct {
	root string
	out  []string
}

// visit reads one entry: a directory go would skip is skipped, and a
// go.mod names its directory a module.
func (found *finding) visit(path string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if entry.IsDir() {
		skip := path != found.root &&
			skipped(found.root, path, entry.Name())
		if skip {
			return filepath.SkipDir
		}
		return nil
	}
	if entry.Name() == "go.mod" {
		// the path is under the root the walk began at, so Rel can
		rel, _ := filepath.Rel(found.root, filepath.Dir(path))
		found.out = append(found.out, rel)
	}
	return nil
}

// packages finds every module under root and asks go for the packages in
// each. whatever go cannot list is returned as broken, with what go said.
func packages(root string, world *contain.World) ([]pkg, []string, error) {
	env := world.Env(world.Tmp())
	found, err := modules(root)
	if err != nil {
		return nil, nil, err
	}
	var pkgs []pkg
	var broken []string
	for _, module := range found {
		listed, said := list(root, module, env)
		pkgs = append(pkgs, listed...)
		broken = append(broken, said...)
	}
	return pkgs, broken, nil
}

// listFormat is the format for go list output. it shows dir, go files,
// test count, and error if any, tab apart, in the order the listed
// fields name.
const listFormat = "{{.Dir}}\t{{join .GoFiles \" \"}}\t" +
	"{{len .TestGoFiles}}\t{{len .XTestGoFiles}}\t" +
	"{{if .Error}}{{printf \"%q\" .Error.Err}}{{end}}"

// the fields of one go list line, as listFormat defines them.
const (
	dirField     = 0    // defined by listFormat: .Dir
	sourcesField = 1    // defined by listFormat: the go files
	testsField   = 2    // defined by listFormat: how many test files
	xtestsField  = 3    // defined by listFormat: how many external
	errorField   = 4    // defined by listFormat: the error, quoted
	listedFields = 5    // defined by listFormat: five, tab apart
	noTestFiles  = "00" // defined here: no test files of either kind
)

// listed is one package as go list printed it, read by its fields.
type listed struct {
	fields []string
}

// field is one of the line's fields by its place.
func (line listed) field(at int) string { return line.fields[at] }

// list finds packages in a module, without the workspace, in the run's
// world. broken lines are modules go cannot list or packages with errors.
func list(root, module string, env []string) (pkgs []pkg, broken []string) {
	cmd := exec.Command("go", "list", "-e", "-f", listFormat, "./...")
	cmd.Dir = filepath.Join(root, module)
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		said := err.Error()
		if errors.As(err, &exit) {
			said = firstLine(exit.Stderr, err)
		}
		return nil, []string{module + ": go list: " + said}
	}
	for text := range strings.SplitSeq(string(out), "\n") {
		line := listed{fields: strings.Split(text, "\t")}
		if len(line.fields) != listedFields {
			// the lines between packages, and the empty last one
			continue
		}
		dir, err := relative(root, line.field(dirField))
		if err != nil {
			said := line.field(dirField) + ": " + err.Error()
			broken = append(broken, said)
			continue
		}
		if quoted := line.field(errorField); quoted != "" {
			// quoted, so a message with a line break or a tab in it
			// is still one field
			said, err := strconv.Unquote(quoted)
			if err != nil {
				said = quoted
			}
			broken = append(broken, dir+": "+said)
			continue
		}
		if line.field(sourcesField) == "" {
			// nothing go compiles here, so nothing to change
			continue
		}
		testFiles := line.field(testsField) + line.field(xtestsField)
		found := pkg{dir: dir, module: module,
			tested: testFiles != noTestFiles}
		for _, name := range strings.Fields(line.field(sourcesField)) {
			source := filepath.Join(dir, name)
			found.sources = append(found.sources, source)
		}
		pkgs = append(pkgs, found)
	}
	return pkgs, broken
}

// relative is dir from root, with symlinks resolved.
func relative(root, dir string) (string, error) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	return filepath.Rel(root, dir)
}
