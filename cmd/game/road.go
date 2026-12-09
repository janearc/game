package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sticky"
)

// orNone returns a remote, or says there is none and where to add it.
func orNone(url, dotfile string) string {
	if url == "" {
		return "(none; add it to " + dotfile + ")"
	}
	return url
}

// releaseBranch is what a remote road takes: main, or an rc as
// rc-v0.1.13. work branches stay on local roads.
var releaseBranch = regexp.MustCompile(
	`^(main|rc-v[0-9]+\.[0-9]+\.[0-9]+)$`)

// leavesRefused refuses a branch that is not main or an rc when the road
// is remote. git's own account of where the push goes is used, so a
// remote's name and git's url rewrites count.
func leavesRefused(here repo.Repo, road, branch string) error {
	if releaseBranch.MatchString(branch) || !here.Leaves(road) {
		return nil
	}
	return fmt.Errorf("%s is not main or an rc; the remote road %s "+
		"takes only main and rc branches, as rc-v0.1.13", branch, road)
}

// pushRoad sends the branch you are on to the road. it says the push on
// out after it succeeds, so it is never mistaken for a release.
func pushRoad(here repo.Repo, cfg config.Config, out io.Writer) error {
	con := consoleOf(out)
	via, err := wayFor(here, cfg, con)
	if err != nil {
		return err
	}
	return pushTo(here, via, out)
}

// way is the road a verb sends to and the dist it guards, both chosen. a
// verb that commits first resolves it first, so that a refusal or a
// question comes before any work and each is asked at most once.
type way struct {
	road string
	dist string
}

// wayFor chooses the road and then the dist, and refuses a road that is
// also a dist, and a branch the road does not take. stick and unstick
// commit after this, so the refusal comes before their commit.
func wayFor(
	here repo.Repo, cfg config.Config, con console,
) (*way, error) {
	road, err := roadFor(here, cfg, con)
	if err != nil {
		return nil, err
	}
	branch, err := here.Branch()
	if err == nil && branch != "HEAD" {
		if err := leavesRefused(here, road, branch); err != nil {
			return nil, err
		}
	}
	dist, err := distOf(cfg, con)
	if err != nil {
		return nil, err
	}
	mine, _ := cfg.Mine()
	if slices.Contains(mine.Dists(), road) {
		return nil, fmt.Errorf(
			"the road and dist for %s are the same "+
				"remote; they never are",
			cfg.Named(),
		)
	}
	return &way{road: road, dist: dist}, nil
}

// distOf is the dist the project is guarded on: the one it has, the one
// chosen among several, or none. the choice is refused, not guessed.
func distOf(cfg config.Config, con console) (string, error) {
	mine, _ := cfg.Mine()
	return con.choose(several{of: distKind, project: cfg.Named(),
		remotes: mine.Dists(), fallback: mine.DefaultDist()})
}

// pushTo is pushRoad to a road and dist already chosen, so that a verb
// which has chosen them does not ask again.
func pushTo(here repo.Repo, via *way, out io.Writer) error {
	road := via.road
	branch, err := here.Branch()
	if err != nil || branch == "HEAD" {
		return fmt.Errorf(
			"not on a branch; check one out before " +
				"pushing to the road",
		)
	}
	if err := leavesRefused(here, road, branch); err != nil {
		return err
	}
	if err := guard(here, via.dist, out); err != nil {
		return err
	}
	said, err := sticky.Push(here, road, branch)
	if err != nil {
		return explainRejectedPush(err, said, branch)
	}
	fmt.Fprintf(out, "pushed %s to the road, %s\n", branch, road)
	return nil
}

// roadFor returns this project's road or an error explaining why.
func roadFor(
	here repo.Repo, cfg config.Config, con console,
) (string, error) {
	name := cfg.Named()
	mine, held := cfg.Mine()
	if !held {
		return "", cfg.NoBlock()
	}
	roads := mine.Roads()
	if count.None(len(roads)) {
		return "", fmt.Errorf(
			"no road for %s; its block in %s has none",
			name,
			cfg.Dotfile(),
		)
	}
	road, err := con.choose(several{of: roadKind, project: name,
		remotes: roads, fallback: mine.DefaultRoad()})
	if err != nil {
		return "", err
	}
	err = there(road, here.Dir(), name, cfg.Dotfile())
	if err != nil {
		return "", err
	}
	return road, nil
}

// there checks that a remote given as a path on this machine exists. if
// it does not, the error names the path, the project and the config file
// it came from. a relative path is resolved from the repository. urls are
// not checked.
func there(remote_, dir, name, dotfile string) error {
	if repo.Elsewhere(remote_) {
		return nil
	}
	at := remote_
	if !filepath.IsAbs(at) {
		at = filepath.Join(dir, at)
	}
	if _, err := os.Stat(at); err == nil {
		return nil
	}
	where := ""
	if at != remote_ {
		where = " (looked at " + at + ")"
	}
	return fmt.Errorf(
		"the road for %s is not there: %s%s; it is named in %s "+
			"under \"project %s\"",
		name, remote_, where, dotfile, name,
	)
}
