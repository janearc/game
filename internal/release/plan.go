package release

import (
	"strings"

	"github.com/janearc/game/internal/repo"
)

// Line is one line of a plan: an action it would take, a check it made,
// or a check that refuses and the step it refuses at.
type Line struct {
	kind string
	text string
	step string
}

// Would is a line for an action the push would take and a dry run does
// not.
func Would(text string) Line { return Line{kind: "would", text: text} }

// Checked is a line for a check that was made, or a fact that was read.
func Checked(text string) Line { return Line{kind: "check", text: text} }

// Refused is a line for a check that refuses, at a step.
func Refused(step string, why error) Line {
	return Line{kind: "check", text: why.Error(), step: step}
}

// String is the line as it is printed.
func (line Line) String() string {
	if line.step != "" {
		return "check: refuses at " + line.step + ": " + line.text
	}
	return line.kind + ": " + line.text
}

// Step is the step a refusing line refuses at, and empty for any other.
func (line Line) Step() string { return line.step }

// Plan is what Push would do, line by line, with each check made for
// real and each write only told.
type Plan struct {
	lines   []Line
	skipped bool
	held    bool
	read    bool
}

// Read is whether dist was read, so the plan knows its refs.
func (plan Plan) Read() bool { return plan.read }

// Lines are the plan's lines in the order Push takes the steps.
func (plan Plan) Lines() []Line { return plan.lines }

// Skipped is whether dist's main already holds the commit, so no main is
// pushed.
func (plan Plan) Skipped() bool { return plan.skipped }

// Planned walks Push in its order. It makes the checks Push makes, reads
// dist's main as Push does, and writes nothing: no tag, no ref and no
// push.
func Planned(here repo.Repo, asked Options) Plan {
	var plan Plan
	if err := rejectGitRedirects(); err != nil {
		plan.add(Refused("Git environment", err))
		return plan
	}
	if _, err := here.ReleaseDestination(asked.dist); err != nil {
		plan.add(Refused("dist destination", err))
		return plan
	}
	if asked.signed {
		plan.signing(here)
	}
	commit, known := plan.prepared(here, asked)
	refs, read := plan.distRefs(here, asked)
	plan.read = read
	if known && read {
		plan.moved(here, asked, commit, refs.Main())
	}
	if !known {
		plan.found("the commit to push cannot be known")
		return plan
	}
	short := repo.Short(commit)
	plan.skipped = read && refs.Main() == commit
	if plan.skipped {
		plan.found("dist's main already holds " + short +
			", so no main would be pushed")
	}
	if plan.skipped && asked.branch != "" {
		plan.would("nothing: dist's main holds it, so no branch")
		return plan
	}
	if read {
		plan.held = tagged(refs, commit)
		plan.free(asked, refs, commit)
	}
	if plan.held && plan.skipped {
		plan.would("nothing: dist holds the tag and main at " + short)
		return plan
	}
	main := ""
	if read {
		main = refs.Main()
	}
	plan.sending(here, asked, commit, main)
	return plan
}

// add keeps a line.
func (plan *Plan) add(line Line) { plan.lines = append(plan.lines, line) }

// found keeps a fact that was looked at.
func (plan *Plan) found(text string) { plan.add(Checked(text)) }

// would keeps a write that is told and not made.
func (plan *Plan) would(text string) { plan.add(Would(text)) }

// signing checks the signing key and says that it is set, never what it
// is.
func (plan *Plan) signing(here repo.Repo) {
	if err := signable(here); err != nil {
		plan.add(Refused("signing key", err))
		return
	}
	plan.found("signing key: set")
}

// prepared says the prepared release's commit and subject, or why there
// is none, and whether it is known.
func (plan *Plan) prepared(here repo.Repo, asked Options) (string, bool) {
	commit, err := prepared(here, asked.tag)
	if err != nil {
		plan.add(Refused("prepared release", err))
		return "", false
	}
	subject, _ := here.Git("log", "-1", "--format=%s", commit)
	short := repo.Short(commit)
	plan.found("prepared release " + asked.tag + " is " + short + " " +
		subject)
	return commit, true
}

// distRefs reads dist's main, the tag and the branch in one read, the one
// contact with dist, and says what it found of main or why it could not.
func (plan *Plan) distRefs(here repo.Repo, asked Options) (*repo.DistRefs,
	bool) {
	refs, err := here.RemoteRefs(asked.dist, asked.tag, asked.branch)
	if err != nil {
		plan.add(Refused("read dist", err))
		return nil, false
	}
	found := "nothing there yet"
	if refs.Main() != "" {
		found = repo.Short(refs.Main())
	}
	plan.found("read dist's main: " + found)
	return refs, true
}

// free says whether dist has the tag or the branch the push would make,
// which the push refuses.
func (plan *Plan) free(asked Options, refs *repo.DistRefs, commit string) {
	if err := distFree(asked, refs, commit); err != nil {
		plan.add(Refused("dist's refs", err))
		return
	}
	found := "dist has no tag " + asked.tag
	if plan.held {
		found = "dist has the tag " + asked.tag + " at " +
			repo.Short(commit) + " already, this release's own, " +
			"so it is not sent again"
	}
	if asked.branch != "" {
		found += " and no branch " + asked.branch
	}
	plan.found(found)
}

// moved says whether dist's main has moved since the release was
// prepared.
func (plan *Plan) moved(here repo.Repo, asked Options, commit,
	main string) {
	if err := moved(here, asked.tag, commit, main); err != nil {
		plan.add(Refused("dist's main", err))
		return
	}
	plan.found("dist's main has not moved since " + asked.tag +
		" was prepared")
}

// sending is the tag and the push: the tag must be free, and the tag and
// the push are told, not made. Its new tag object ID is not known yet.
func (plan *Plan) sending(here repo.Repo, asked Options, commit, main string) {
	if !plan.held {
		plan.tagging(here, asked, commit)
	}
	args := strings.Join(pushArgs(asked, commit, plan.skipped, plan.held,
		main, "GAME_TAG_OBJECT_ID"), " ")
	plan.would("push plan (not executable): git " + args)
	after := ", and the tag is created privately; " +
		"its object ID is known at push time"
	if plan.held {
		after = ""
	}
	plan.would("the push carries " + Guard + " so the guard lets it " +
		"through" + after)
}

// tagging is the private tag that would be made: it must be free here,
// and is told, not made.
func (plan *Plan) tagging(here repo.Repo, asked Options, commit string) {
	if err := tagFree(here, asked.tag); err != nil {
		plan.add(Refused("tag", err))
	} else {
		plan.found("tag " + asked.tag + " is free here")
	}
	kind := "annotated"
	if asked.signed {
		kind = "signed"
	}
	short := repo.Short(commit)
	plan.would("make the " + kind + " tag " + asked.tag + " on " + short)
}
