package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/fingerprint"
	"github.com/janearc/game/internal/lint"
	"github.com/janearc/game/internal/release"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sticky"
	"github.com/janearc/game/internal/sweep"
	"github.com/janearc/puzzlemouth/pzm"
)

// releaseVerb handles four forms: TAG, diff TAG, push TAG and stack TAG.
func releaseVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	if err := release.CheckGitEnvironment(); err != nil {
		return err
	}
	form, tag, err := releaseForm(call.Args())
	if err != nil {
		return err
	}
	if err := releaseFlagsFit(form, call); err != nil {
		return err
	}
	ask := releaseCheckAsk{mean: call.On("i-mean-it"), fresh: call.On("fresh")}
	ways := pushWays{publish: call.On("publish"), sign: call.On("sign"),
		pr: call.On("pr")}
	from := valueOr(call, "from", "dist")
	switch form {
	case "stack":
		return releaseStack(here, cfg, tag, from, ask, call.Out(),
			build, built)
	case "diff":
		return releaseDiff(here, cfg, tag, neverWords(), call.Out())
	case "push":
		return releasePush(here, cfg, tag, ways, call.Out(), build,
			built)
	}
	return releasePrepare(here, cfg, tag, ask, call.Out(), build, built)
}

// releaseFlags are the flags each form of release takes. a flag the form
// does not take is refused.
var releaseFlags = map[string][]string{
	"":      {"i-mean-it", "fresh"},
	"stack": {"from", "i-mean-it", "fresh"},
	"push":  {"publish", "sign", "pr"},
	"diff":  nil,
}

// releaseFlagNames are the flags release has, in the order they are
// checked.
var releaseFlagNames = []string{"i-mean-it", "from", "publish", "sign",
	"pr", "fresh"}

// releaseFlagsFit refuses a flag that the form of release does not take.
func releaseFlagsFit(form string, call pzm.Call) error {
	given := map[string]bool{"i-mean-it": call.On("i-mean-it"),
		"from": call.Given("from"), "publish": call.On("publish"),
		"sign": call.On("sign"), "pr": call.On("pr"), "fresh": call.On("fresh")}
	for _, name := range releaseFlagNames {
		if !given[name] {
			continue
		}
		if !slices.Contains(releaseFlags[form], name) {
			return fmt.Errorf("%s: --%s is a flag it does not take",
				strings.TrimSpace("release "+form), name)
		}
	}
	return nil
}

// releaseDiff is game release diff TAG. it shows what a release now would
// send to dist, with the sweep's refusals first. it sweeps for never and
// says it on out.
func releaseDiff(here repo.Repo, cfg config.Config, tag string,
	never sweep.Never, out io.Writer) error {
	con := consoleOf(out)
	name, dist, err := distFor(cfg, "nothing to diff against", con)
	if err != nil {
		return err
	}
	opts := releaseOptions(name, dist, tag, cfg)
	// the setting values are the release's refusal, not the diff's
	opts = opts.Refusing(nil)
	diff, err := release.Diff(here, opts)
	if err != nil {
		return err
	}
	unread, err := release.Below(here, opts)
	if err != nil {
		return err
	}
	what := name
	if tag != "" {
		what = name + " " + tag
	}
	if never.Empty() {
		fmt.Fprintf(out, "release diff %s: this game was built "+
			"without never-words, so the sweep below did not "+
			"look for them, and a release would refuse\n", what)
	}
	for _, line := range unread {
		fmt.Fprintf(out, "would be refused: %s\n", line)
	}
	tellDiff(out, what, *diff)
	return nil
}

// tellDiff prints a diff. it says if there is nothing to send, else the two
// ends, the stat, what the sweep would refuse, and the patch.
func tellDiff(out io.Writer, what string, diff release.Difference) {
	if diff.Same() {
		fmt.Fprintf(
			out,
			"release diff %s: dist already has this tree, "+
				"so a release would change nothing\n",
			what,
		)
		tellLeft(out, diff)
		return
	}
	from := "an empty dist"
	if diff.Parent() != "" {
		from = repo.Short(diff.Parent())
	}
	to := repo.Short(diff.Tree())
	fmt.Fprintf(out, "release diff %s: %s -> %s\n\n", what, from, to)
	tellLeft(out, diff)
	// Repo.Git trims the stat, so the leading space and the trailing
	// newline are put back here.
	fmt.Fprintf(out, " %s\n", diff.Stat())
	// the sweep's hits are printed first, because any one of them
	// stops the release.
	for _, hit := range diff.Hits() {
		fmt.Fprintf(out, "would be refused: %s\n", hit)
	}
	fmt.Fprintln(out)
	fmt.Fprint(out, diff.Patch())
}

// tellLeft says each working list the release left out, one line each. a
// release never carries a todo or remaining file, and says so rather than
// leave it out in silence.
func tellLeft(out io.Writer, diff release.Difference) {
	for _, file := range diff.Left() {
		fmt.Fprintf(out, "left out, a working list: %s\n", file)
	}
}

// releaseForms is the words release knows after itself. any other word
// that is not a flag is a tag.
var releaseForms = map[string]bool{"diff": true, "push": true, "stack": true}

// releaseForm reads the words after release into a form, a tag and the
// flags, with the form and the tag in either order. a word release does not
// know stops it, and a form that needs a tag says so.
func releaseForm(words []string) (form, tag string, err error) {
	for _, word := range words {
		switch {
		case releaseForms[word] && form == "":
			form = word
		case !releaseForms[word] && tag == "":
			tag = word
		default:
			return "", "", unknownWord(word, firstTag(words))
		}
	}
	if tag == "" && form != "diff" {
		want := "game release TAG"
		if form != "" {
			want = "game release " + form + " TAG"
		}
		return "", "", fmt.Errorf(
			"release wants a tag: %s; nothing was prepared",
			want,
		)
	}
	return form, tag, nil
}

// firstTag is the first word that is not a form, or TAG.
func firstTag(words []string) string {
	for _, word := range words {
		if !releaseForms[word] {
			return word
		}
	}
	return "TAG"
}

// unknownWord is the error for a word release does not know.
func unknownWord(word, tag string) error {
	return fmt.Errorf(
		"release: %q is not a word release knows; nothing was "+
			"prepared and nothing was pushed. did you mean game "+
			"release diff %s, or game release push %s",
		word,
		tag,
		tag,
	)
}

// noDistForRelease is why a block with no dist cannot release.
const noDistForRelease = "nowhere for a release to go: this tree " +
	"builds locally and that is all"

// distFor is the project's name and its dist, or why no dist is available.
// with several dists it is the one chosen, and never one game picks.
func distFor(
	cfg config.Config, why string, con console,
) (name, dist string, err error) {
	name = cfg.Named()
	mine, held := cfg.Mine()
	if !held {
		return name, "", cfg.NoBlock()
	}
	dists := mine.Dists()
	if count.None(len(dists)) {
		return name, "", fmt.Errorf(
			"%s has no dist in its block in %s, so there is %s",
			name,
			cfg.Dotfile(),
			why,
		)
	}
	dist, err = distOf(cfg, con)
	return name, dist, err
}

// releaseOptions returns the release package's options. they hold the
// project, its dist and tag, and everything the sweep refuses.
func releaseOptions(name, dist, tag string, cfg config.Config) release.Options {
	asked := release.For(name, dist, tag).
		Swept(neverWords(), cfg.Exclude(), cfg.SweepAllow()).
		ExcludingExact(cfg.ExcludeExact()).
		Omitting(cfg.Omit()).
		By(cfg.Author()).
		Refusing(slices.Collect(maps.Values(cfg.Set()))).
		PatchedFrom(cfg.Patches())
	if cfg.ProjectLicense() {
		return asked.ProjectLicensed(cfg.License())
	}
	return asked.Licensed(cfg.License())
}

// releaseCheckAsk controls the release check gates.
type releaseCheckAsk struct {
	mean, fresh bool
	// seal, when set, is the fingerprint's run: see coverAsk.
	seal *sealing
}

// releaseChecks is what a release passes before a commit is cut. every
// needed setting is set, the lint is at zero unless meant, go's own
// checks pass where there is a module, and the test targets pass.
//
// go decides whether it can reuse a package test result unless fresh
// tests were requested.
//
// the tests run with coverage, with the go test words game check --cover
// gives them, so go keeps one result for both and a release after a
// check that passed runs nothing again. the release's fingerprint is
// made of that run.
//
// with lint harden in the .game, the layers beyond the source rules
// run last, over binaries freshly built, and their findings refuse the
// release as the lint's do, unless meant.
func releaseChecks(here repo.Repo, cfg config.Config, ask releaseCheckAsk,
	by runner, out io.Writer) error {
	if err := needsSet(cfg, out); err != nil {
		return err
	}
	rules, err := lint.Describe(cfg.Lint())
	if err != nil {
		return err
	}
	if err := lintClean(here, rules, ask.mean, out); err != nil {
		return err
	}
	// the Go checks run where check finds Go: a root module, or nested
	// ones with no go.work at the root, by the rule check keeps.
	if hasModules(here) {
		measured := releaseCover(ask)
		if err := checkWith(here, cfg, by, out, measured); err != nil {
			return err
		}
	}
	for _, target := range cfg.Targets() {
		if !testTarget(target.Name()) {
			continue
		}
		err := buildTarget(here, cfg, target.Name(), out)
		if err != nil {
			return err
		}
	}
	if !rules.Harden() {
		return nil
	}
	beyond, err := hardenBuilt(here, cfg, by.command(), out)
	if err != nil {
		return err
	}
	return refuseHardened(beyond, ask.mean, out)
}

// releaseCover is the cover ask of a release's tests: measured, as game
// check --cover measures, with no report, and fresh when asked.
func releaseCover(ask releaseCheckAsk) coverAsk {
	return coverAsk{measure: true, fresh: ask.fresh, seal: ask.seal}
}

// needsSet refuses a release while a needed setting is unset, saying
// each on out.
func needsSet(cfg config.Config, out io.Writer) error {
	miss := cfg.Missing()
	if count.None(len(miss)) {
		return nil
	}
	for _, need := range miss {
		fmt.Fprintf(out, "release: %s is needed: %s\n", need.Name(),
			need.Why())
	}
	return fmt.Errorf("refused: set the needed settings in " +
		"~/.config/game/config first")
}

// lintClean refuses a release on any lint finding unless meant, saying
// each on out.
func lintClean(here repo.Repo, rules lint.Lint, mean bool,
	out io.Writer) error {
	found, err := rules.Run(here)
	if err != nil {
		return err
	}
	if count.None(len(found)) || mean {
		return nil
	}
	for _, finding := range found {
		fmt.Fprintln(out, finding)
	}
	return fmt.Errorf("refused: the lint found %d; a release "+
		"takes none (--i-mean-it overrides)", len(found))
}

// hardenBuilt is the harden layers beyond the source rules, over
// binaries built now rather than whatever bin/ held: a stale bin/
// audited clean would be a false claim about the tree being released.
// a tree whose commands cannot be listed is refused, saying why.
func hardenBuilt(here repo.Repo, cfg config.Config, by runner,
	out io.Writer) ([]lint.Finding, error) {
	has, err := hasCommands(here.Dir())
	if err != nil {
		return nil, err
	}
	if has {
		if err := buildBinaries(here, cfg, madeBy(here), by, out,
			false); err != nil {
			return nil, err
		}
	}
	return hardenBeyondSource(here.Dir(), by)
}

// refuseHardened says each harden finding on out and refuses, unless
// meant: --i-mean-it is the glass to break when a release has to go
// out over a finding, and it breaks here as it does over the lint.
func refuseHardened(found []lint.Finding, mean bool, out io.Writer) error {
	if none(found) {
		return nil
	}
	for _, finding := range found {
		fmt.Fprintln(out, finding)
	}
	if mean {
		fmt.Fprintf(out, "release: harden found %d, and you meant it\n",
			len(found))
		return nil
	}
	return fmt.Errorf(
		"refused: harden found %d; a release "+
			"takes none (--i-mean-it overrides)",
		len(found),
	)
}

// testTarget returns true if the name is "test" or starts with "test-".
func testTarget(name string) bool {
	return name == "test" || strings.HasPrefix(name, "test-")
}

// releasePrepare is game release TAG. it runs the gate and the checks, then
// keeps one flat commit at the release ref for its push.
func releasePrepare(
	here repo.Repo,
	cfg config.Config,
	tag string,
	ask releaseCheckAsk,
	out io.Writer,
	gameCommit, gameBuilt string,
) error {
	if err := release.CheckGitEnvironment(); err != nil {
		return err
	}
	if err := needStamp(gameCommit, gameBuilt); err != nil {
		return err
	}
	if err := refuseStuck(here, "flat tree"); err != nil {
		return err
	}
	name, dist, err := distFor(cfg, noDistForRelease, consoleOf(out))
	if err != nil {
		return err
	}
	if err := guard(here, dist, out); err != nil {
		return err
	}
	source, err := releaseSource(here)
	if err != nil {
		return err
	}
	opts := releaseOptions(name, dist, tag, cfg).FromCommit(source)
	if err := belowRead(here, opts, out); err != nil {
		return err
	}
	if err := release.Preflight(here, opts); err != nil {
		return err
	}
	filed, err := checkedAndFiled(here, cfg, tag, source, ask, out)
	if err != nil {
		return err
	}
	opts = opts.Carrying(filed.path, filed.body)
	res, err := release.Prepare(here, opts)
	if err != nil {
		return err
	}
	commit := repo.Short(res.Commit())
	fmt.Fprintf(out, "release %s %s: prepared %s, tree %s\n", name, tag,
		commit, res.Tree())
	fmt.Fprintf(
		out,
		"send it with: game release push %s, to dist (clean): %s\n",
		tag,
		dist,
	)
	return nil
}

// checkedAndFiled runs the release's checks, refuses if the commit
// changed while they ran, and is the fingerprint of the tests they ran,
// for the release to carry, for a tree check finds Go in, a root module
// or nested ones; none for another.
func checkedAndFiled(here repo.Repo, cfg config.Config, tag, source string,
	ask releaseCheckAsk, out io.Writer) (carriedFile, error) {
	ask.seal = &sealing{}
	if err := releaseChecks(here, cfg, ask, nil, out); err != nil {
		return carriedFile{}, err
	}
	if err := releaseStillAt(here, source); err != nil {
		return carriedFile{}, err
	}
	if !hasModules(here) {
		return carriedFile{}, nil
	}
	return fileFingerprint(here, tag, source, ask.seal, out)
}

// releaseSource captures a clean checkout before its checks begin.
func releaseSource(here repo.Repo) (string, error) {
	clean, err := fingerprint.Clean(here)
	if err != nil {
		return "", err
	}
	if !clean {
		return "", fmt.Errorf("the tree is dirty; commit first, to the road")
	}
	return here.Git("rev-parse", "--verify", "HEAD^{commit}")
}

// releaseStillAt refuses changes observed across the check interval.
func releaseStillAt(here repo.Repo, source string) error {
	now, err := releaseSource(here)
	if err != nil {
		return err
	}
	if now != source {
		return fmt.Errorf("the checked-out commit changed during " +
			"release checks; try again")
	}
	return nil
}

// belowRead refuses uncovered omit, exclude or sweep allow settings
// in a .game or .game5 below the top. a release reads only the top's
// settings, so such a line would do nothing.
// each is said on out.
func belowRead(here repo.Repo, opts release.Options, out io.Writer) error {
	unread, err := release.Below(here, opts)
	if err != nil {
		return err
	}
	if count.None(len(unread)) {
		return nil
	}
	for _, line := range unread {
		fmt.Fprintf(out, "refused: %s\n", line)
	}
	return fmt.Errorf("refused: %d said below the top; a release reads "+
		"only the top's .game and .game5, so say each there", len(unread))
}

// needStamp refuses to make or push a release from a binary that can't say
// which commit it came from. commit and at are the commit a game was
// built from and that commit's time: for this binary, build and built.
func needStamp(commit, at string) error {
	if at != "" && commit != "dev" {
		return nil
	}
	return fmt.Errorf(
		"this game was built by go rather than by game, so it cannot " +
			"say which commit it is. a release is a claim and it " +
			"wants a tool with provenance: run game build in game's " +
			"clone, then try again with bin/game",
	)
}

// export writes a commit's tree into a directory, starting git and tar
// with command.
func export(
	here repo.Repo,
	commit, dir string,
	command func(string, ...string) *exec.Cmd,
) error {
	archive := command("git", "-C", here.Dir(), "archive", commit)
	untar := command("tar", "-x", "-C", dir)
	pipe, err := archive.StdoutPipe()
	if err != nil {
		return err
	}
	untar.Stdin = pipe
	var said strings.Builder
	untar.Stderr = &said
	if err := untar.Start(); err != nil {
		return err
	}
	archiveErr := archive.Run()
	tarErr := untar.Wait()
	var refused *exec.ExitError
	if errors.As(archiveErr, &refused) && refused.Exited() {
		return archiveErr
	}
	if tarErr != nil {
		text := strings.TrimSpace(said.String())
		return fmt.Errorf("tar: %s: %w", text, tarErr)
	}
	return archiveErr
}

// stuckPush refuses release push on a claimed repository.
func stuckPush(here repo.Repo, cfg config.Config, out io.Writer) error {
	mine, _ := cfg.Mine()
	branch, err := onBranch(here)
	if err != nil {
		return err
	}
	roads := mine.Roads()
	if count.Positive(len(roads)) {
		con := consoleOf(out)
		road, err := roadFor(here, cfg, con)
		if err != nil {
			return err
		}
		behind, err := sticky.Behind(here, road, branch)
		if err != nil {
			return fmt.Errorf(
				"stuck, and the road could not be read: %v",
				err,
			)
		}
		if count.Positive(behind) {
			return mergeFirst()
		}
	}
	return fmt.Errorf(
		"stuck: unstick first, then release again, so the flat " +
			"commit carries no trace of the claim",
	)
}

// mergeFirst is the error when the road is ahead of a claimed tree.
func mergeFirst() error {
	return fmt.Errorf(
		"cannot un-stick, sticker has changes which require " +
			"merge; pull or build first",
	)
}

// pushWays are the ways release push can go: confirmed as a publish, with
// a signed tag, and as a pull request in place of a push to main.
type pushWays struct {
	publish, sign, pr bool
}

// gameStamp is the commit a game was built from and that commit's time.
type gameStamp struct {
	commit, built string
}

// pushGates is what a release push passes before anything is sent: the
// guard on dist, a game that can say what it is, and the word to publish.
func pushGates(
	here repo.Repo, dist, tag string, ways pushWays, stamp gameStamp,
	out io.Writer,
) error {
	if err := guard(here, dist, out); err != nil {
		return err
	}
	if err := needStamp(stamp.commit, stamp.built); err != nil {
		return err
	}
	return needPublish(here, dist, tag, ways.publish)
}

// releasePush sends the prepared commit and its tag to dist, and opens
// its pull request with gh when asked.
func releasePush(
	here repo.Repo,
	cfg config.Config,
	tag string,
	ways pushWays,
	out io.Writer,
	gameCommit, gameBuilt string,
) error {
	hub := ghCLI{dir: here.Dir(), run: ghExec{}}
	return releasePushVia(here, cfg, tag, ways, hub, out, gameCommit,
		gameBuilt)
}

// releasePushVia is releasePush with the GitHub it opens a pull request
// on given.
func releasePushVia(
	here repo.Repo,
	cfg config.Config,
	tag string,
	ways pushWays,
	hub github,
	out io.Writer,
	gameCommit, gameBuilt string,
) error {
	if err := release.CheckGitEnvironment(); err != nil {
		return err
	}
	if stuck, err := isStuck(here); err != nil {
		return err
	} else if stuck {
		return stuckPush(here, cfg, out)
	}
	name, dist, err := distFor(cfg, noDistForRelease, consoleOf(out))
	if err != nil {
		return err
	}
	slug, err := prSlug(here, ways, dist)
	if err != nil {
		return err
	}
	stamp := gameStamp{commit: gameCommit, built: gameBuilt}
	if err := pushGates(here, dist, tag, ways, stamp, out); err != nil {
		return err
	}
	res, err := release.Push(here, pushOptions(name, dist, tag, ways))
	if err != nil {
		return err
	}
	commit := repo.Short(res.Commit())
	if ways.pr {
		pr := pullRequestOf(slug, name, tag)
		err = pullRequested(hub, res, pr, tag, dist, out)
	} else {
		told := "dist (clean): " + dist + ": main at " + commit +
			", tagged " + tag + "\n"
		fmt.Fprint(out, told)
		painted(out, here.Dir(), cfg.Named())
	}
	if err != nil {
		return err
	}
	// a release is what was pushed, so its hooks run here and not when
	// one is prepared
	runHooks(hooked{here: here, cfg: cfg, verb: "release",
		extra: []string{"release=" + tag, "dist=" + dist}}, out)
	return nil
}

// needPublish refuses a push to a dist that is not a path on this
// machine unless --publish says it is meant: such a push publishes.
func needPublish(here repo.Repo, dist, tag string, publish bool) error {
	if !here.Leaves(dist) || publish {
		return nil
	}
	return fmt.Errorf(
		"%s is not a path on this machine, so this push "+
			"publishes. that is a deliberate act and it "+
			"wants the word: game release push %s "+
			"--publish. preparing a release needs no "+
			"such thing",
		dist,
		tag,
	)
}

// prSlug is the GitHub repository a --pr push opens its pull request on,
// read from the effective destination, or empty with no --pr. A
// destination that names none refuses --pr before anything is pushed.
func prSlug(here repo.Repo, ways pushWays, dist string) (string, error) {
	if !ways.pr {
		return "", nil
	}
	target, err := here.ReleaseDestination(dist)
	if err != nil {
		return "", err
	}
	slug, err := githubRepo(target)
	if err != nil {
		return "", fmt.Errorf("--pr opens a pull request on GitHub, "+
			"and dist %s is not a GitHub repository: %v", target,
			err)
	}
	return slug, nil
}

// pushOptions is the push of a release asked for the ways given: signed,
// and to a release branch for a pull request.
func pushOptions(name, dist, tag string, ways pushWays) release.Options {
	asked := release.For(name, dist, tag)
	if ways.sign {
		asked = asked.Signed()
	}
	if ways.pr {
		asked = asked.ToBranch(prBranch(tag))
	}
	return asked
}

// hookMark is the line that says a pre-push hook is game's to rewrite.
const hookMark = "# game: the guard on dist"

// guard installs the pre-push hook that refuses any push to dist that
// did not come from game release push. a pre-push hook that is not
// game's is left alone, and guard says so.
func guard(here repo.Repo, dist string, out io.Writer) error {
	plan, err := planGuard(here, dist)
	if err != nil {
		return err
	}
	switch plan.state {
	case guardNone:
		return nil
	case guardForeign:
		fmt.Fprintf(
			out,
			"guard: %s is not game's; dist is not guarded here\n",
			plan.path,
		)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(plan.path), hooksFolder); err != nil {
		return err
	}
	return os.WriteFile(plan.path, []byte(plan.script), runnable)
}

// guardState is what guard finds at the pre-push hook of the repository.
type guardState int

// the states: no dist to guard, a hook of game's to write, a hook of
// game's that already says the same, one of game's to rewrite, and a hook
// that is not game's.
const (
	guardNone guardState = iota
	guardWrite
	guardSame
	guardRewrite
	guardForeign
)

// guardPlan is where the guard goes, what it says, and what guard finds
// there. guard acts on it and a dry run only tells it.
type guardPlan struct {
	path   string
	script string
	state  guardState
}

// planGuard reads the repository and says what guard would do. it writes
// nothing.
func planGuard(here repo.Repo, dist string) (*guardPlan, error) {
	if dist == "" {
		return &guardPlan{state: guardNone}, nil
	}
	dir, err := here.Git("rev-parse", "--git-path", "hooks")
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(dir) {
		dir = here.Path(dir)
	}
	targets, err := here.PushTargets(dist)
	if err != nil {
		return nil, fmt.Errorf("guard: resolving dist: %w", err)
	}
	plan := &guardPlan{path: filepath.Join(dir, "pre-push"),
		script: guardScriptTargets(dist, targets), state: guardWrite}
	info, err := os.Lstat(plan.path)
	if errors.Is(err, os.ErrNotExist) {
		return plan, nil
	}
	if err != nil {
		return nil, fmt.Errorf("guard: inspect %s: %w", plan.path, err)
	}
	if !info.Mode().IsRegular() {
		plan.state = guardForeign
		return plan, nil
	}
	hook, err := os.ReadFile(plan.path)
	if err != nil {
		return nil, fmt.Errorf("guard: read %s: %w", plan.path, err)
	}
	switch {
	case !strings.Contains(string(hook), hookMark):
		plan.state = guardForeign
	case string(hook) == plan.script:
		plan.state = guardSame
	default:
		plan.state = guardRewrite
	}
	return plan, nil
}

// guardScriptTargets records the currently resolved URLs and rechecks a
// named remote at push time. Configuration changes can still invalidate a
// recorded URL, so the guard is a convenience rather than a boundary.
func guardScriptTargets(dist string, targets []string) string {
	quoted := strings.ReplaceAll(dist, "'", "'\\''")
	var script strings.Builder
	script.WriteString("#!/bin/sh\n" + hookMark +
		". only game release push sends to it.\n" +
		"dist='" + quoted + "'\n" +
		"destination=$2\n" +
		"[ \"$" + guardName() + "\" = 1 ] && exit 0\n" +
		"refuse() { echo \"refused: $destination is dist; only game release push " +
		"sends there\" >&2; exit 1; }\n" +
		"[ \"$1\" = \"$dist\" ] && refuse\n" +
		"[ \"$2\" = \"$dist\" ] && refuse\n")
	for _, target := range targets {
		quoted := strings.ReplaceAll(target, "'", "'\\''")
		script.WriteString("[ \"$2\" = '" + quoted + "' ] && refuse\n")
	}
	script.WriteString("if git remote get-url --push --all -- \"$dist\" " +
		"2>/dev/null | ( while IFS= read -r target; do\n" +
		"  [ \"$2\" = \"$target\" ] && exit 0\n" +
		"done; exit 1 ); then\n  refuse\nfi\nexit 0\n")
	return script.String()
}

// runnable is the mode a hook is written with: the owner writes, and
// everyone reads and runs it, defined as 0755 in sys/stat.h's bits.
const runnable = 0o755

// hooksFolder is the mode a hooks folder is made with: core.hooksPath
// may name one that every account pushing from here shares, so everyone
// enters it, defined as 0755 in sys/stat.h's bits.
const hooksFolder = 0o755

// guardName is the name of the guard's variable, before its equals
// sign in release.Guard.
func guardName() string {
	name, _, _ := strings.Cut(release.Guard, "=")
	return name
}
