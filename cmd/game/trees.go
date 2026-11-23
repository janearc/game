package main

import (
	"fmt"
	"io"
	"os"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// trees is game trees. it shows the block this repository matched, its
// roads and dists, numbered when there are several, and whether the dist
// is guarded, on out. when .game has stack lines it also lists each
// member, its ref and where it resolves.
func trees(here repo.Repo, cfg config.Config, out io.Writer) error {
	mine, held := cfg.Mine()
	if !held {
		fmt.Fprintf(out, "a local build: %v\n", cfg.NoBlock())
	}
	dotfile := cfg.Dotfile()
	tellRemotes(out, "road", mine.Roads(), mine.DefaultRoad(), dotfile)
	tellRemotes(out, "dist", mine.Dists(), mine.DefaultDist(), dotfile)
	tellPlaces(out, here, cfg, "member", cfg.Stack())
	tellPlaces(out, here, cfg, "include", cfg.Includes())
	dist, why := guardDist(cfg, mine, consoleOf(out))
	if why != "" {
		fmt.Fprintf(out, "guard: %s\n", why)
		return nil
	}
	return guard(here, dist, out)
}

// tellPlaces lists each of the members, or the includes, by the word
// given, with its ref and where it resolves for dist and for road.
func tellPlaces(
	out io.Writer, here repo.Repo, cfg config.Config, word string,
	listed []config.Member,
) {
	for _, member := range listed {
		fmt.Fprintf(out, "%s %s %s\n", word, member.Name(),
			member.Ref())
		atDist := placeOf(here, cfg, "dist", member)
		atRoad := placeOf(here, cfg, "road", member)
		fmt.Fprintf(out, "\tdist: %s\n\troad: %s\n", atDist, atRoad)
	}
}

// guardDist is the dist the guard goes on, or why it goes on none. trees
// is a look and never refuses, so a choice that cannot be made is said on
// the guard line. game does not choose among several dists, and a
// GAME_ROAD or GAME_DIST that matches none is said.
func guardDist(
	cfg config.Config, mine config.Project, con console,
) (dist, why string) {
	roads := mine.Roads()
	if os.Getenv(roadKind.env) != "" && count.Positive(len(roads)) {
		_, err := con.choose(several{of: roadKind, project: cfg.Named(),
			remotes: roads, fallback: mine.DefaultRoad()})
		if err != nil {
			return "", err.Error()
		}
	}
	many := len(mine.Dists()) > count.One
	if many && os.Getenv(distKind.env) == "" && mine.DefaultDist() == "" {
		return "", "it goes on one dist and there are several; set " +
			distKind.env + " to choose it"
	}
	dist, err := distOf(cfg, con)
	if err != nil {
		return "", err.Error()
	}
	return dist, ""
}

// tellRemotes says the remotes of one kind: the one, or each of several
// numbered from one in the order the block says them, or that there is
// none and where to add it.
func tellRemotes(out io.Writer, word string, urls []string, chosen,
	dotfile string) {
	switch {
	case count.None(len(urls)):
		fmt.Fprintf(out, "%s: %s\n", word, orNone("", dotfile))
	case len(urls) == count.One:
		fmt.Fprintf(out, "%s: %s\n", word, urls[count.First])
	default:
		for at, url := range urls {
			number := count.Next(at)
			shown := url
			if url == chosen {
				shown += " (default)"
			}
			fmt.Fprintf(out, "%s %d: %s\n", word, number, shown)
		}
	}
}

// placeOf is where a stack member resolves for the kind of remote asked
// for, dist or road, or the refusal build stack would meet there.
func placeOf(
	here repo.Repo, cfg config.Config, from string, member config.Member,
) string {
	urls := cfg.Remotes(from == "dist")[member.Name()]
	if len(urls) > count.One {
		return severalForMember(cfg, member.Name(), from, urls).Error()
	}
	remotes := map[string]string{}
	if count.Positive(len(urls)) {
		remotes[member.Name()] = urls[count.First]
	}
	lookup := memberURL(here, cfg, remotes, from)
	found, err := lookup(member.Name())
	if err != nil {
		return err.Error()
	}
	return found
}
