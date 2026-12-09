package mutants

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/contain"
	findmodules "github.com/janearc/game/internal/modules"
)

// modules is the directories under root holding a go.mod, from the root.
// internal/modules walks them, and skips what go would skip.
func modules(root string) ([]string, error) {
	return findmodules.Dirs(root)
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
