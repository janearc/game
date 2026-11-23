package repo

import (
	"fmt"
	"strings"
)

// Elsewhere is whether git would read this url or path as another
// machine. File urls are here. So are paths with a slash before any colon.
//
// Any other form with a colon is elsewhere: a scheme, a transport helper
// (name::address) or host:path. So is any form this does not know. The
// wrong answer is then the safe one.
func Elsewhere(url string) bool {
	if strings.HasPrefix(url, "file://") {
		return false
	}
	host, _, colon := strings.Cut(url, ":")
	return colon && !strings.Contains(host, "/")
}

// Leaves is whether a push of dist goes to another machine. dist is what
// git is given to push to: a remote's name, a url or a path.
//
// Git's own account of where it goes is used. That counts a remote's push
// url and the rewrites in git's config. When git cannot say it is yes.
func (tree Repo) Leaves(dist string) bool {
	targets, err := tree.pushTargets(dist)
	if err != nil || len(targets) == 0 {
		return true
	}
	for _, target := range targets {
		if target == "" || Elsewhere(target) {
			return true
		}
	}
	return false
}

// PushTargets gives the current push destinations for a remote or URL.
// Git configuration may change after this snapshot is read.
func (tree Repo) PushTargets(dist string) ([]string, error) {
	return tree.pushTargets(dist)
}

// pushTargets is everywhere git sends a push of dist. Git sends a remote's
// name to each of its push urls. Anything else is rewritten as git
// rewrites it. PushInsteadOf comes first, then insteadOf.
func (tree Repo) pushTargets(dist string) ([]string, error) {
	named, err := tree.Git("remote", "get-url", "--push", "--all", "--", dist)
	if err == nil {
		return strings.Split(named, "\n"), nil
	}
	listing := []string{"config", "--null", "--list"}
	config, err := tree.output("", nil, listing)
	if err != nil {
		return nil, err
	}
	return []string{pushRewrite(dist, config)}, nil
}

// pushRewrite applies Git's most specific push rewrite, then its ordinary
// rewrite if no push-specific rule matches.
func pushRewrite(dist, config string) string {
	if target, done := rewritten(dist, rulesIn(config, ".pushinsteadof")); done {
		return target
	}
	target, _ := rewritten(dist, rulesIn(config, ".insteadof"))
	return target
}

// rule is one url.BASE.insteadOf line of git's config: any url that
// begins with instead begins with base.
type rule struct {
	base, instead string
}

// rulesIn is the rules of one kind in config. Config is the output of
// git config --null --list. Kind is the end of the key in lower case:
// .insteadof or .pushinsteadof.
func rulesIn(config, kind string) []rule {
	var rules []rule
	for _, entry := range strings.Split(config, "\x00") {
		key, value, _ := strings.Cut(entry, "\n")
		inner, begins := strings.CutPrefix(key, "url.")
		base, ends := strings.CutSuffix(inner, kind)
		if begins && ends {
			rules = append(rules, rule{base: base, instead: value})
		}
	}
	return rules
}

// rewritten is url with the longest matching rule applied, and whether
// any rule matched.
func rewritten(url string, rules []rule) (string, bool) {
	var best rule
	matched := false
	for _, one := range rules {
		longer := !matched || len(one.instead) > len(best.instead)
		if strings.HasPrefix(url, one.instead) && longer {
			best, matched = one, true
		}
	}
	return best.base + strings.TrimPrefix(url, best.instead), matched
}

// ReleaseDestination verifies that one Git destination is used for both
// reading and pushing. Keep passing dist itself to Git: passing the resolved
// URL would allow Git to apply another rewrite to it.
func (tree Repo) ReleaseDestination(dist string) (string, error) {
	// Do not trim whitespace from URLs: it can be part of a local path.
	// Git's line-delimited output cannot disambiguate a newline inside a URL,
	// so refuse it rather than guessing.
	push, err := tree.output("", nil, []string{
		"remote", "get-url", "--push", "--all", "--", dist,
	})
	var targets []string
	if err == nil {
		targets = strings.Split(strings.TrimSuffix(push, "\n"), "\n")
	} else {
		config, err := tree.output("", nil, []string{"config", "--null", "--list"})
		if err != nil {
			return "", fmt.Errorf("resolving push destination: %w", err)
		}
		targets = []string{pushRewrite(dist, config)}
	}
	if len(targets) != 1 || targets[0] == "" ||
		strings.ContainsAny(targets[0], "\r\n") {
		return "", fmt.Errorf(
			"release needs exactly one unambiguous push destination")
	}
	read, err := tree.output("", nil, []string{
		"ls-remote", "--get-url", "--", dist,
	})
	if err != nil || !strings.HasSuffix(read, "\n") {
		return "", fmt.Errorf("cannot resolve release read destination")
	}
	read = strings.TrimSuffix(read, "\n")
	if read == "" || strings.ContainsAny(read, "\r\n") {
		return "", fmt.Errorf(
			"cannot resolve an unambiguous release read destination")
	}
	if read != targets[0] {
		return "", fmt.Errorf("release reads %q but pushes to %q; "+
			"use one destination", read, targets[0])
	}
	return read, nil
}
