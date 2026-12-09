package main

// the cover profile of a repository of more than one module. every
// module's tests write their profile under the root's bin/.cover, and
// check merges them into one.
//
// this says which module holds each file the profile names, so it is
// named from the repository root, and splits the profile by module for
// go's html report.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/janearc/game/internal/modules"
)

// errOutsideModules is a profile that names a file no module of the
// repository holds: what it measured cannot be named, so not floored.
var errOutsideModules = errors.New("cover: the profile names a file in " +
	"no module of the repository")

// modulePart is where a module's share of the merged profile is
// written for go's html report, from the repository root.
func modulePart(rel string) string {
	if rel == modules.Root {
		return filepath.Join(goFolder, "html.out")
	}
	return filepath.Join(goFolder, "html-"+moduleSlug(rel)+".out")
}

// htmlReport is where a module's html report is written, from the
// repository root; the root's is where it always was.
func htmlReport(rel string) string {
	if rel == modules.Root {
		return goHTML
	}
	return filepath.Join(goFolder, "go-"+moduleSlug(rel)+".html")
}

// ownerOf is the module that holds a file the profile names by import
// path, and the file from the repository root. the module with the
// longest path that holds it wins; a module with no path holds, by its
// directory, what no named one does. a file no module holds is an error.
func ownerOf(found []modules.Module, file string) (modules.Module, string,
	error) {
	owner, rest, owned := modules.OfPath(found, file)
	if !owned {
		owner, owned = namelessModule(found)
		rest = file
	}
	if !owned {
		return modules.Module{}, "", fmt.Errorf("%w: %s",
			errOutsideModules, file)
	}
	return owner, path.Join(owner.Rel, rest), nil
}

// namelessModule is the first module whose go.mod names no path.
func namelessModule(found []modules.Module) (modules.Module, bool) {
	for _, module := range found {
		if module.Path == "" {
			return module, true
		}
	}
	return modules.Module{}, false
}

// repositoryNamed names each file from the repository root at dir, by
// the module that holds it, and is the set of names.
func repositoryNamed(dir string, files []covered) (map[string]bool,
	error) {
	found, err := modulesUnder(dir, nil)
	if err != nil {
		return nil, err
	}
	measured := map[string]bool{}
	for at := range files {
		_, rel, err := ownerOf(found, files[at].path)
		if err != nil {
			return nil, err
		}
		files[at].path = rel
		measured[rel] = true
	}
	return measured, nil
}

// profileByModule splits a merged profile by the module that holds each
// block's file: for each module's directory, the mode line and its
// blocks. a module with no block has no part. a file's blocks come on
// many lines, so its owner is found once and kept.
func profileByModule(found []modules.Module, merged string) (
	map[string]string, error) {
	head, rest, _ := strings.Cut(merged, "\n")
	builders := map[string]*strings.Builder{}
	owners := map[string]string{}
	for line := range strings.SplitSeq(rest, "\n") {
		if line == "" {
			continue
		}
		rel, err := ownerKept(found, owners, line)
		if err != nil {
			return nil, err
		}
		part, begun := builders[rel]
		if !begun {
			part = &strings.Builder{}
			part.WriteString(head + "\n")
			builders[rel] = part
		}
		part.WriteString(line + "\n")
	}
	parts := make(map[string]string, len(builders))
	for rel, part := range builders {
		parts[rel] = part.String()
	}
	return parts, nil
}

// ownerKept is the directory of the module that holds a profile line's
// file, found by ownerOf the first time the file is met and kept in
// owners after.
func ownerKept(found []modules.Module, owners map[string]string,
	line string) (string, error) {
	file, _, _ := strings.Cut(line, ":")
	if rel, kept := owners[file]; kept {
		return rel, nil
	}
	owner, _, err := ownerOf(found, file)
	if err != nil {
		return "", err
	}
	owners[file] = owner.Rel
	return owner.Rel, nil
}

// coverModulesHTML writes go's html report for each module that has a
// part of the merged profile at dir, go run in the module's directory.
func coverModulesHTML(dir string, found []modules.Module, by runner,
	out io.Writer) error {
	top, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	parts, err := partsAt(root, found)
	if err != nil {
		return err
	}
	for _, module := range found {
		part, held := parts[module.Rel]
		if !held {
			continue
		}
		err := moduleHTML(root, top, module.Rel, part, by, out)
		if err != nil {
			return err
		}
	}
	return nil
}

// partsAt is the merged profile under root, split by module.
func partsAt(root *os.Root, found []modules.Module) (map[string]string,
	error) {
	merged, err := root.ReadFile(goProfile)
	if err != nil {
		return nil, err
	}
	return profileByModule(found, string(merged))
}

// moduleHTML writes one module's part of the profile and turns it into
// its html report, go run in the module's directory and given both by
// their whole paths under top.
func moduleHTML(root *os.Root, top, rel, part string, by runner,
	out io.Writer) error {
	err := root.WriteFile(modulePart(rel), []byte(part), profileMode)
	if err != nil {
		return err
	}
	report := filepath.Join(top, htmlReport(rel))
	at := filepath.Join(top, filepath.FromSlash(rel))
	_, err = by(at, "go", "tool", "cover",
		"-html="+filepath.Join(top, modulePart(rel)), "-o", report)
	if err != nil {
		return inModule(rel, err)
	}
	_, err = fmt.Fprintf(out, "cover: html report at %s\n", report)
	return err
}
