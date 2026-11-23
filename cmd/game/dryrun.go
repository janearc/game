package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/release"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// asksPush is whether a release call is the push form.
func asksPush(call pzm.Call) bool {
	form, _, err := releaseForm(call.Args())
	return err == nil && form == "push"
}

// dryRefusal is the refusal release gives before it does anything, for a
// form it does not know, a tag it lacks or a flag the form does not take.
// a dry run gives it too, and does not say "would run" in its place.
//
// a push given a flag it does not take is left to the plan, which says
// so as one of its checks.
func dryRefusal(call pzm.Call) error {
	form, _, err := releaseForm(call.Args())
	if err != nil || form == "push" {
		return err
	}
	return releaseFlagsFit(form, call)
}

// planPush is --dry-run on release push, from the call pzm made: the
// flags the push is given, and the plan for it.
func planPush(here repo.Repo, cfg config.Config, call pzm.Call) error {
	form, tag, err := releaseForm(call.Args())
	if err != nil {
		return err
	}
	ways := pushWays{publish: call.On("publish"), sign: call.On("sign"),
		pr: call.On("pr")}
	flags := releaseFlagsFit(form, call)
	out := call.Out()
	return releasePlan(here, cfg, tag, ways, flags, out, build, built)
}

// dryPush is a dry run of release push as it is told: each line on out,
// and the first step that would refuse.
type dryPush struct {
	out     io.Writer
	refused string
}

// say tells a line, and keeps the first step that refuses.
func (dry *dryPush) say(line release.Line) {
	fmt.Fprintln(dry.out, line.String())
	if dry.refused == "" && line.Step() != "" {
		dry.refused = line.Step()
	}
}

// would tells a write that a dry run does not make.
func (dry *dryPush) would(text string) { dry.say(release.Would(text)) }

// found tells a fact that was looked at.
func (dry *dryPush) found(text string) { dry.say(release.Checked(text)) }

// check tells a check: its refusal at the step, or what it found.
func (dry *dryPush) check(step string, err error, found string) {
	if err != nil {
		dry.say(release.Refused(step, err))
		return
	}
	dry.found(found)
}

// releasePlan is game release push TAG --dry-run. it walks releasePush in
// its order, makes every check for real and tells every write instead of
// making it. it reads dist's main, the tag and the branch in one read, as
// the push does, and nothing else of dist.
//
// it keeps going past a refusal, says every check it can, and refuses at
// the end when the push would.
func releasePlan(
	here repo.Repo,
	cfg config.Config,
	tag string,
	ways pushWays,
	flags error,
	out io.Writer,
	gameCommit, gameBuilt string,
) error {
	if err := release.CheckGitEnvironment(); err != nil {
		return err
	}
	dry := &dryPush{out: out}
	dry.check("flags", flags, "the flags fit release push")
	dry.stuck(here, cfg, out)
	con := consoleOf(out)
	name, dist, err := distFor(cfg, noDistForRelease, con)
	dry.check("dist", err, "dist is "+dist+" ("+howChosen(cfg)+")")
	stamp := gameStamp{commit: gameCommit, built: gameBuilt}
	if err != nil {
		dry.check("stamp", needStamp(stamp.commit, stamp.built),
			"this game can say which commit it is")
		dry.found("the rest cannot be known without a dist")
		dry.closing(distNotChosen)
		return dry.verdict()
	}
	slug, err := prSlug(here, ways, dist)
	if ways.pr {
		dry.check("github repository", err, "GitHub repository "+slug)
	}
	dry.gates(here, dist, tag, ways, stamp)
	rel := release.Planned(here, pushOptions(name, dist, tag, ways))
	for _, line := range rel.Lines() {
		dry.say(line)
	}
	if ways.pr {
		dry.opening(slug, name, tag, rel.Skipped())
	}
	dry.hooks(here, cfg, tag, dist)
	dry.closing(readOf(rel))
	return dry.verdict()
}

// closing tells what the plan read, as the end of the sentence says of
// dist, and that it wrote nothing.
func (dry *dryPush) closing(ofDist string) {
	dry.found("this plan read this repository's refs and config" +
		ofDist + "; it wrote nothing")
}

// the ways a plan ends its closing line of dist.
const (
	distWasRead    = ", and dist's refs in one read"
	distNotChosen  = "; dist was not read"
	distUnreadable = "; dist could not be read"
)

// readOf is how a plan's closing line speaks of dist: read, or not.
func readOf(rel release.Plan) string {
	if rel.Read() {
		return distWasRead
	}
	return distUnreadable
}

// stuck is the claim check release push makes first: a claimed tree is
// refused with the reason stuckPush gives.
func (dry *dryPush) stuck(here repo.Repo, cfg config.Config,
	out io.Writer) {
	claimed, err := isStuck(here)
	if err == nil && claimed {
		err = stuckPush(here, cfg, out)
	}
	dry.check("stuck", err, "this tree holds no claim")
}

// howChosen is how the dist came to be the one, in the order choose takes
// them: the variable, the only one, the block's default, or a terminal.
func howChosen(cfg config.Config) string {
	mine, _ := cfg.Mine()
	switch {
	case os.Getenv(distKind.env) != "":
		return "chosen by " + distKind.env
	case len(mine.Dists()) == count.One:
		return "the only one"
	case mine.DefaultDist() != "":
		return "the default"
	}
	return "chosen on the terminal"
}

// gates tells the guard, the stamp and the publish word, in the order
// pushGates takes them.
func (dry *dryPush) gates(here repo.Repo, dist, tag string, ways pushWays,
	stamp gameStamp) {
	dry.guard(here, dist)
	dry.check("stamp", needStamp(stamp.commit, stamp.built),
		"this game can say which commit it is")
	found := "dist is a path on this machine, so --publish is not needed"
	if here.Leaves(dist) {
		found = "--publish was given"
	}
	dry.check("publish", needPublish(here, dist, tag, ways.publish), found)
}

// guard tells what guard would do about the pre-push hook.
func (dry *dryPush) guard(here repo.Repo, dist string) {
	plan, err := planGuard(here, dist)
	if err != nil {
		dry.say(release.Refused("guard", err))
		return
	}
	switch plan.state {
	case guardWrite:
		dry.would("write the guard " + plan.path)
	case guardRewrite:
		dry.would("rewrite the guard " + plan.path)
	case guardSame:
		dry.found("the guard " + plan.path +
			" is already game's and says the same")
	case guardForeign:
		dry.found(plan.path + " is not game's, so dist is not guarded")
	}
}

// pullRequest tells the pull request --pr would open, with gh's command
// as a person would run it. a push main already holds opens none.
func (dry *dryPush) opening(slug, name, tag string, skipped bool) {
	if skipped {
		dry.would("open no pull request: dist's main holds the release")
		return
	}
	pr := pullRequestOf(slug, name, tag)
	dry.would("open the pull request: " + pr.byHand())
	dry.would("pull request title: " + pr.title)
	dry.would("pull request body: " + pr.body)
}

// hooks tells each release hook that would run, as written, and the
// environment game would add to its own for it.
func (dry *dryPush) hooks(here repo.Repo, cfg config.Config, tag,
	dist string) {
	after := hooked{here: here, cfg: cfg, verb: "release",
		extra: []string{"release=" + tag, "dist=" + dist}}
	given := strings.Join(after.added(), " ")
	for _, hook := range cfg.Hooks() {
		if hook.Verb() != after.verb {
			continue
		}
		ran := "run the release hook (" + hook.Where() + "): "
		dry.would(ran + hook.Command())
		dry.would("  the hook gets game's environment and: " + given)
	}
}

// verdict tells whether the push would go ahead, and is an error when it
// would refuse.
func (dry *dryPush) verdict() error {
	if dry.refused == "" {
		fmt.Fprintln(dry.out, "dry run: the push would go ahead")
		return nil
	}
	said := "dry run: the push would refuse at " + dry.refused
	fmt.Fprintln(dry.out, said)
	return errors.New(said)
}
