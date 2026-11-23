package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

type readyTip struct{ ref, oid string }

// readyEnv disables lazy fetching and inherited Git trace output.
func readyEnv() []string {
	env := []string{"GIT_NO_LAZY_FETCH=1"}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "GIT_TRACE") {
			env = append(env, key+"=0")
		}
	}
	return env
}

// readyVerb compares branch tips with the named or checked-out local branch.
func readyVerb(here repo.Repo, _ config.Config, call pzm.Call) error {
	args := call.Args()
	if len(args) > 1 {
		return fmt.Errorf("ready takes at most one local branch name")
	}
	if len(args) == 1 {
		return readyAsked(here, args[0], call.On("all"), call.Out())
	}
	branch, err := here.Branch()
	if err != nil {
		return fmt.Errorf("ready: find the current branch: %w", err)
	}
	if branch == "HEAD" {
		return fmt.Errorf("ready: check out a branch or name a local branch")
	}
	return readyAsked(here, branch, call.On("all"), call.Out())
}

// ready fetches origin into a disposable bare repository, never this checkout.
func ready(here repo.Repo, base string, out io.Writer) error {
	return readyAsked(here, base, true, out)
}

// readyAsked shows unmerged tips by default and all tips when asked.
func readyAsked(here repo.Repo, base string, all bool, out io.Writer) error {
	if base == "" || strings.HasPrefix(base, "-") ||
		strings.HasPrefix(base, "refs/") ||
		plumbing.ReferenceName("refs/heads/"+base).Validate() != nil {
		return fmt.Errorf("ready needs a local branch name, got %q", base)
	}
	env := readyEnv()
	baseRef := "refs/heads/" + base
	baseOID, err := here.GitEnv(
		env, "rev-parse", "--verify", baseRef+"^{commit}")
	if err != nil {
		return fmt.Errorf("RC %q is not a local branch: %w", base, err)
	}
	shallow, err := here.GitEnv(env, "rev-parse", "--is-shallow-repository")
	if err != nil || shallow != "false" {
		return fmt.Errorf(
			"ready: shallow or unreadable history; readiness is unknown")
	}
	cfg, err := here.GitEnv(env, "config", "--null", "--list")
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(cfg, "\x00") {
		key, _, _ := strings.Cut(entry, "\n")
		key = strings.ToLower(key)
		if key == "extensions.partialclone" ||
			strings.HasPrefix(key, "remote.") && strings.HasSuffix(key, ".promisor") {
			return fmt.Errorf("ready: partial clone; readiness is unknown")
		}
	}
	if reason := readyHistoryUncertain(here); reason != "" {
		return fmt.Errorf("ready: %s", reason)
	}
	mergeUncertain := readyUncertain(here, cfg)
	url, err := here.GitEnv(env, "remote", "get-url", "origin")
	if err != nil || url == "" {
		return fmt.Errorf("ready: origin cannot be resolved; readiness is unknown")
	}
	if !repo.Elsewhere(url) && !strings.HasPrefix(url, "file://") &&
		!filepath.IsAbs(url) {
		url = filepath.Join(here.Dir(), url)
	}
	scratch, err := readyScratch(here)
	if err != nil {
		return fmt.Errorf("ready: scratch repository: %w", err)
	}
	defer os.RemoveAll(scratch)
	fmt.Fprintln(out, "ready: fetching origin...")
	if err := readyFetch(scratch, url); err != nil {
		return fmt.Errorf(
			"ready: origin could not be fetched; readiness is unknown: %w", err)
	}
	shallow, err = readyGit(scratch, "rev-parse", "--is-shallow-repository")
	if err != nil || strings.TrimSpace(shallow) != "false" {
		return fmt.Errorf("ready: origin has shallow history; readiness is unknown")
	}
	if err := readyAttach(here, scratch); err != nil {
		return fmt.Errorf(
			"ready: cannot read local objects; readiness is unknown: %w", err)
	}
	local, err := here.GitEnv(env, "for-each-ref",
		"--format=%(refname)%00%(objectname)%00%(symref)", "refs/heads/")
	if err != nil {
		return fmt.Errorf("ready: local branches: %w", err)
	}
	remote, err := readyGit(scratch, "for-each-ref",
		"--format=%(refname)%00%(objectname)%00%(symref)", "refs/remotes/origin/")
	if err != nil {
		return fmt.Errorf("ready: origin branches: %w", err)
	}
	tips, err := readyRefs(local + "\n" + remote)
	if err != nil {
		return err
	}
	current, err := here.GitEnv(env, "rev-parse", "--verify", baseRef+"^{commit}")
	if err != nil || current != baseOID {
		return fmt.Errorf("ready: RC moved during the fetch; run ready again")
	}
	ids := make(map[string]bool)
	for _, tip := range tips {
		ids[tip.oid] = true
	}
	lines := []string{}
	for oid := range ids {
		lines = append(lines, oid)
	}
	sort.Strings(lines)
	graphInput := strings.Join(append(lines, baseOID), "\n") + "\n"
	history, err := readyGitIn(
		scratch, graphInput, "rev-list", "--parents", "--stdin")
	if err != nil {
		return fmt.Errorf(
			"ready: a branch history is incomplete; readiness is unknown: %w", err)
	}
	graph := make(map[string][]string)
	for _, line := range strings.Split(strings.TrimSpace(history), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			graph[fields[0]] = fields[1:]
		}
	}
	for _, tip := range tips {
		if _, ok := graph[tip.oid]; !ok {
			return fmt.Errorf(
				"ready: %s is not a readable commit; readiness is unknown", tip.ref)
		}
	}
	fmt.Fprintf(out, "RC %s at %s\n", baseRef, baseOID)
	fmt.Fprintln(out, "origin fetched for this view; "+
		"results are pinned to the shown commits")
	fmt.Fprintln(out, "each merge is previewed independently against the RC, "+
		"not as a sequence")
	fmt.Fprintln(out, "indentation means the branch above contains "+
		"the one below; no local branch means the name is absent locally")
	if len(tips) == 0 {
		fmt.Fprintln(out, "no branches found")
		return nil
	}
	return readyShow(here, scratch, baseOID, tips, graph, mergeUncertain, all, out)
}

// readyRefs reads all local and freshly fetched origin branch refs.
func readyRefs(list string) ([]readyTip, error) {
	var tips []readyTip
	for _, line := range strings.Split(list, "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\x00")
		if len(fields) != 3 || fields[1] == "" || fields[2] != "" {
			return nil, fmt.Errorf(
				"ready: unreadable or symbolic branch; readiness is unknown")
		}
		tips = append(tips, readyTip{fields[0], fields[1]})
	}
	sort.Slice(tips, func(i, j int) bool { return tips[i].ref < tips[j].ref })
	return tips, nil
}

// readyShow gives each distinct commit one place in the ancestry DAG. An
// edge says that the parent contains the child; equal tips share a line.
func readyShow(here repo.Repo, scratch, base string, tips []readyTip,
	graph map[string][]string, mergeUncertain string, all bool, out io.Writer) error {
	names := map[string][]string{}
	local := map[string]bool{}
	origin := map[string]bool{}
	for _, tip := range tips {
		if strings.HasPrefix(tip.ref, "refs/heads/") {
			local[strings.TrimPrefix(tip.ref, "refs/heads/")] = true
		}
	}
	for _, tip := range tips {
		name := tip.ref
		if strings.HasPrefix(name, "refs/remotes/origin/") {
			origin[tip.oid] = true
		}
		if strings.HasPrefix(name, "refs/remotes/origin/") &&
			!local[strings.TrimPrefix(name, "refs/remotes/origin/")] {
			name += " (no local branch of this name)"
		}
		names[tip.oid] = append(names[tip.oid], name)
	}
	var ids []string
	for id := range names {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if !all {
		inBase := readyReachable(base, graph)
		ids = slices.DeleteFunc(ids, func(id string) bool {
			return !origin[id] || id == base || inBase[id]
		})
		if len(ids) == 0 {
			fmt.Fprintln(out, "no origin branches have commits outside the RC")
			return nil
		}
	}
	fmt.Fprintf(out, "ready: checking %d branch tips\n", len(ids))
	contains := readyAncestors(ids, base, graph)
	children, child := readyEdges(ids, contains)
	inspect := newReadyInspector(here, scratch)
	if mergeUncertain == "" {
		var pending []string
		for _, id := range ids {
			if id != base && !contains[base][id] {
				pending = append(pending, id)
			}
		}
		inspect.prepare(base, pending)
	}
	results := map[string]string{}
	shown := map[string]bool{}
	var printNode func(string, string)
	printNode = func(id, indent string) {
		sort.Strings(names[id])
		if shown[id] {
			fmt.Fprintf(out, "%scontains %s %s (also shown above)\n",
				indent, strings.Join(names[id], ", "), id)
			return
		}
		shown[id] = true
		if _, ok := results[id]; !ok {
			if id == base || contains[base][id] {
				results[id] = "already in RC"
			} else if mergeUncertain != "" {
				results[id] = mergeUncertain
			} else {
				results[id] = inspect.merge(base, id)
			}
		}
		line := fmt.Sprintf("%s%s %s: %s",
			indent, strings.Join(names[id], ", "), id, results[id])
		if !all {
			var also []string
			for _, sub := range children[id] {
				if shown[sub] {
					also = append(also, names[sub]...)
				}
			}
			if len(also) > 0 {
				sort.Strings(also)
				line += "; also contains " + strings.Join(also, ", ")
			}
		}
		fmt.Fprintln(out, line)
		for _, sub := range children[id] {
			if !all && shown[sub] {
				continue
			}
			printNode(sub, indent+"  ")
		}
	}
	for _, id := range ids {
		if !child[id] {
			printNode(id, "")
		}
	}
	return nil
}

// readyAncestors keeps only relationships among the selected branch tips.
// Traversing their full history is necessary, but retaining every commit
// for every branch makes a large shared history consume excessive memory.
func readyAncestors(ids []string, base string,
	graph map[string][]string) map[string]map[string]bool {
	contains := map[string]map[string]bool{}
	wanted := make(map[string]bool, len(ids)+1)
	for _, id := range ids {
		wanted[id] = true
	}
	wanted[base] = true
	for _, id := range append(ids, base) {
		found := map[string]bool{}
		for ancestor := range readyReachable(id, graph) {
			if wanted[ancestor] {
				found[ancestor] = true
			}
		}
		contains[id] = found
	}
	return contains
}

// readyReachable walks a tip's ancestors once, including non-tip commits.
func readyReachable(id string, graph map[string][]string) map[string]bool {
	seen := map[string]bool{}
	pending := append([]string(nil), graph[id]...)
	for len(pending) > 0 {
		at := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[at] {
			continue
		}
		seen[at] = true
		pending = append(pending, graph[at]...)
	}
	return seen
}

// readyEdges keeps only direct containment relationships between branch tips.
func readyEdges(ids []string, contains map[string]map[string]bool) (
	map[string][]string, map[string]bool) {
	sort.Slice(ids, func(i, j int) bool {
		if len(contains[ids[i]]) != len(contains[ids[j]]) {
			return len(contains[ids[i]]) > len(contains[ids[j]])
		}
		return ids[i] < ids[j]
	})
	children := map[string][]string{}
	child := map[string]bool{}
	for _, parent := range ids {
		for _, below := range ids {
			if parent == below || !contains[parent][below] {
				continue
			}
			direct := true
			for _, middle := range children[parent] {
				if contains[middle][below] {
					direct = false
					break
				}
			}
			if direct {
				children[parent] = append(children[parent], below)
				child[below] = true
			}
		}
	}
	return children, child
}

// readyHistoryUncertain detects settings that may change commit ancestry.
func readyHistoryUncertain(here repo.Repo) string {
	for _, key := range []string{
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_REPLACE_REF_BASE", "GIT_NO_REPLACE_OBJECTS", "GIT_SHALLOW_FILE",
		"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE"} {
		if os.Getenv(key) != "" {
			return "unknown: custom git environment"
		}
	}
	replacements, err := here.GitEnv(readyEnv(), "for-each-ref",
		"--format=%(refname)", "refs/replace/")
	if err != nil || replacements != "" {
		return "unknown: replacement objects may change history"
	}
	grafts, err := here.GitEnv(
		readyEnv(), "rev-parse", "--git-path", "info/grafts")
	if err != nil {
		return "unknown: cannot inspect grafts"
	}
	if !filepath.IsAbs(grafts) {
		grafts = filepath.Join(here.Dir(), grafts)
	}
	if _, err := os.Stat(grafts); err == nil || !os.IsNotExist(err) {
		return "unknown: grafts may change history"
	}
	return ""
}

// readyUncertain detects merge drivers and attributes outside committed trees.
// The scratch repository cannot execute the caller's drivers.
func readyUncertain(here repo.Repo, cfg string) string {
	for _, entry := range strings.Split(cfg, "\x00") {
		key, _, _ := strings.Cut(entry, "\n")
		key = strings.ToLower(key)
		if key == "core.attributesfile" || key == "core.autocrlf" ||
			key == "core.eol" || key == "core.safecrlf" ||
			key == "diff.renames" || key == "diff.renamelimit" ||
			strings.HasPrefix(key, "merge.") {
			return "unknown: custom merge drivers or attributes configured"
		}
	}
	indexed, err := here.GitEnv(readyEnv(), "ls-files", "--stage", "-z")
	if err != nil {
		return "unknown: cannot inspect index attributes"
	}
	for _, entry := range strings.Split(indexed, "\x00") {
		_, path, found := strings.Cut(entry, "\t")
		if found && (path == ".gitattributes" ||
			strings.HasSuffix(path, "/.gitattributes")) {
			return "unknown: index attributes may change the merge"
		}
	}
	info, err := here.GitEnv(
		readyEnv(), "rev-parse", "--git-path", "info/attributes")
	if err != nil {
		return "unknown: cannot inspect attributes"
	}
	if !filepath.IsAbs(info) {
		info = filepath.Join(here.Dir(), info)
	}
	paths := []string{info, "/etc/gitattributes"}
	execPath, err := here.GitEnv(readyEnv(), "--exec-path")
	if err != nil || execPath == "" {
		return "unknown: cannot inspect system attributes"
	}
	paths = append(paths,
		filepath.Join(execPath, "..", "..", "etc", "gitattributes"))
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".config", "git", "attributes"))
	} else {
		return "unknown: cannot inspect global attributes"
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		paths = append(paths, filepath.Join(xdg, "git", "attributes"))
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return "unknown: external attributes may change the merge"
		} else if !os.IsNotExist(err) {
			return "unknown: cannot inspect external attributes"
		}
	}
	return ""
}

// readyScratch isolates writes and git configuration from the working repo.
func readyScratch(here repo.Repo) (string, error) {
	env := readyEnv()
	format, err := here.GitEnv(env, "rev-parse", "--show-object-format")
	if err != nil || (format != "sha1" && format != "sha256") {
		return "", fmt.Errorf("cannot determine the object format")
	}
	dir, err := os.MkdirTemp("", "game-ready-*")
	if err != nil {
		return "", err
	}
	if _, err := readyGit(dir, "init", "--bare", "--quiet", "--template=",
		"--object-format="+format); err != nil {
		return "", errors.Join(err, os.RemoveAll(dir))
	}
	return dir, nil
}

// readyAttach shares local objects only after origin's shallow boundary is
// known. Sharing them sooner can conceal that boundary during the fetch.
func readyAttach(here repo.Repo, scratch string) error {
	common, err := here.GitEnv(readyEnv(), "rev-parse", "--git-common-dir")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(here.Dir(), common)
	}
	objects, err := filepath.Abs(filepath.Join(common, "objects"))
	if err != nil || strings.ContainsAny(objects, "\r\n") {
		return fmt.Errorf("cannot name the object store")
	}
	return os.WriteFile(filepath.Join(scratch, "objects", "info", "alternates"),
		[]byte(objects+"\n"), 0600)
}

// readyGit runs only against the scratch repository with no inherited git
// configuration or environment, so a merge cannot run a configured driver.
func readyGit(dir string, args ...string) (string, error) {
	return readyGitIn(dir, "", args...)
}

// readyGitIn runs a scratch Git command with input on standard input.
func readyGitIn(dir, input string, args ...string) (string, error) {
	cmd := readyCommand(dir, input, args...)
	out, err := cmd.Output()
	return string(out), err
}

// readyCommand builds a git command that runs in dir and reads input on its
// standard input. It drops every inherited GIT_ variable and the system and
// global configuration, so the result does not depend on the caller's Git
// environment, and it never asks for a password on a terminal.
func readyCommand(dir, input string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Stdin = strings.NewReader(input)
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(key, "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_ATTR_NOSYSTEM=1",
		"GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// readyFetch reads origin into the scratch repository, without running hooks.
// Git's normal credentials are available for this read, but merge previews
// use readyGit and never inherit a configured merge driver.
func readyFetch(dir, url string) error {
	return readyFetchRefs(dir, url, "+refs/heads/*:refs/remotes/origin/*")
}

// readyFetchBranch reads only the requested road branch into scratch.
func readyFetchBranch(dir, url, branch string) error {
	return readyFetchRefs(dir, url,
		"refs/heads/"+branch+":refs/remotes/road/"+branch)
}

// readyFetchRefs fetches a bounded selection of refs into scratch.
func readyFetchRefs(dir, url, refs string) error {
	command := func(args ...string) (string, error) {
		cmd := exec.Command("git",
			append([]string{"-c", "core.hooksPath=" + os.DevNull}, args...)...)
		cmd.Dir = dir
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if strings.HasPrefix(key, "GIT_TRACE") {
				continue
			}
			switch key {
			case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE",
				"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
				"GIT_SHALLOW_FILE":
				continue
			}
			cmd.Env = append(cmd.Env, entry)
		}
		cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}
	resolved, err := command("ls-remote", "--get-url", "--", url)
	if err != nil || resolved != url {
		return fmt.Errorf(
			"the URL is rewritten again in the scratch repository")
	}
	_, err = command("fetch", "--no-tags", "--no-write-fetch-head",
		"--no-recurse-submodules", "--no-auto-maintenance", "--update-shallow",
		"--", url, refs)
	return err
}

// readyMerge uses Git's real merge machinery, with only the pinned commits.
// A standalone preview uses one inspector; ready reuses one across tips.
func readyMerge(here repo.Repo, scratch, base, tip string) string {
	return newReadyInspector(here, scratch).merge(base, tip)
}
