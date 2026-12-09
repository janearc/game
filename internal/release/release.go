// Package release cuts what leaves. a release is one flat commit of the
// whole tree, with none of the road to it.
//
// Prepare builds the commit from the current branch, on top of dist's main.
// it checks the tree, sweeps it, and stores it under refs/game/release.
//
// Push sends a prepared release to dist.
package release

import (
	"fmt"
	"os"
	"strings"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/fingerprint"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sweep"
)

// errNoNeverWords is why a game built without never-words will not release.
var errNoNeverWords = fmt.Errorf("this game was built without " +
	"never-words, so it cannot sweep for them: configure the list, run " +
	"game build in game's clone, and release again with bin/game")

// Options are what a release needs to know. For makes them with what
// every release has: the project, the dist and the tag. The rest is
// said by a method each.
type Options struct {
	source string // immutable source commit, empty for HEAD
	name   string // the project, which names the release commit
	dist   string // the clean remote, a path or url
	tag    string // the release's tag, v0.3.0 say
	// never is the never-words game was built with.
	never        sweep.Never
	exclude      []string // path prefixes the sweep leaves alone, kept verbatim
	excludeExact []string // individual files the sweep leaves alone
	// allow is the kinds of sweep hit this repository accepts, per file.
	allow map[string][]string
	// omit is files and directories left out of every release. exclude
	// only skips scanning.
	omit   []string
	author string // the author's name, refused in the released tree
	// license is a path to the license every release carries. empty means
	// the release keeps the repository's license.
	license        string
	projectLicense bool
	values         []string // your setting values, refused in the tree
	// patches is the directories .game names where a stack keeps its
	// members' patches beside patches/.
	patches []string
	// qualifier is asked about a stack before its ref is written. Nil
	// asks no one.
	qualifier func(Stacked) error
	signed    bool   // the tag is signed with the caller's own git settings
	branch    string // dist's branch the push goes to, empty for main
	// carried is a file put into the release tree that the source
	// commit does not hold; none when its path is empty.
	carried carried
}

// carried is a file a release puts into its tree: its path there and
// its body.
type carried struct {
	path string
	body string
}

// Carrying is the options with a file put into the release tree at path,
// with body, that the source commit does not hold: a record made after
// the source was chosen, as the release's fingerprint is. the working
// tree is not touched.
func (asked Options) Carrying(path, body string) Options {
	asked.carried = carried{path: path, body: body}
	return asked
}

// withCarried is the release tree with the carried file put in, or the
// tree as it was when nothing is carried.
func withCarried(here repo.Repo, asked Options, tree string) (string,
	error) {
	if asked.carried.path == "" {
		return tree, nil
	}
	return here.TreeWithFile(tree, asked.carried.path, asked.carried.body)
}

// For is a release of the project name to dist at tag, with nothing
// else asked yet.
func For(name, dist, tag string) Options {
	return Options{name: name, dist: dist, tag: tag}
}

// FromCommit pins the source whose tree a prepared release uses.
func (asked Options) FromCommit(commit string) Options {
	asked.source = commit
	return asked
}

// revision is the source commit, or HEAD when none was pinned.
func (asked Options) revision() string {
	if asked.source != "" {
		return asked.source
	}
	return "HEAD"
}

// Swept is the options with what the sweep is held to: the never-words
// game was built with, the path prefixes it leaves alone, and the
// kinds of hit each file may carry.
func (asked Options) Swept(never sweep.Never, exclude []string,
	allow map[string][]string) Options {
	asked.never, asked.exclude, asked.allow = never, exclude, allow
	return asked
}

// ExcludingExact leaves individual paths out of the sweep.
func (asked Options) ExcludingExact(paths []string) Options {
	asked.excludeExact = paths
	return asked
}

// Omitting is the options with the files and directories every
// release leaves out.
func (asked Options) Omitting(omit []string) Options {
	asked.omit = omit
	return asked
}

// By is the options with the author's name, refused in the released
// tree.
func (asked Options) By(author string) Options {
	asked.author = author
	return asked
}

// Licensed is the options with the path of the license every release
// carries.
func (asked Options) Licensed(path string) Options {
	asked.license = path
	asked.projectLicense = false
	return asked
}

// ProjectLicensed confines a repository-supplied license to its tree.
func (asked Options) ProjectLicensed(path string) Options {
	asked.license = path
	asked.projectLicense = true
	return asked
}

// Refusing is the options with the setting values refused in the tree.
func (asked Options) Refusing(values []string) Options {
	asked.values = values
	return asked
}

// PatchedFrom is the options with the directories a stack keeps its
// members' patches in, beside patches/.
func (asked Options) PatchedFrom(dirs []string) Options {
	asked.patches = dirs
	return asked
}

// Signed is the options with the tag signed, by the signing settings of
// the caller's own git.
func (asked Options) Signed() Options {
	asked.signed = true
	return asked
}

// ToBranch is the options with the push going to a branch of dist in
// place of its main.
func (asked Options) ToBranch(name string) Options {
	asked.branch = name
	return asked
}

// ref is where a prepared release waits for its push.
func ref(tag string) string { return "refs/game/release/" + tag }

// message is a release commit's whole message: the project and its tag.
func message(name, tag string) string { return name + " " + tag }

// Result says what happened.
type Result struct {
	commit  string
	tree    string
	parent  string // dist's main when the release was prepared, or empty
	skipped bool   // dist's main already has this tree
	hits    []sweep.Hit
}

// Skipped is whether dist's main already held the commit. A push to a
// branch then sends nothing.
func (made Result) Skipped() bool { return made.skipped }

// Commit is the release commit prepared, or the one dist already had.
func (made Result) Commit() string { return made.commit }

// Tree is the flat tree the release carries.
func (made Result) Tree() string { return made.tree }

// releaseTree builds the flat tree with its omissions and licence, and
// reports the working lists it left out.
func releaseTree(here repo.Repo, asked Options) (tree string, left []string,
	err error) {
	omit, left, err := leftOut(here, asked.omit, asked.revision())
	if err != nil {
		return "", nil, err
	}
	if asked.license != "" && asked.projectLicense {
		tree, err = here.TreeWithProjectLicense(
			asked.revision(), omit, "LICENSE.txt", asked.license,
		)
	} else if asked.license != "" {
		tree, err = here.TreeWithLicense(
			asked.revision(), omit, "LICENSE.txt", asked.license,
		)
	} else {
		tree, err = here.TreeWithout(asked.revision(), omit)
	}
	return tree, left, err
}

// plan gives the release tree, the working lists left out, and dist's
// main, fetching main when dist has one.
func plan(here repo.Repo, asked Options) (tree, parent string, left []string,
	err error) {
	tree, left, err = releaseTree(here, asked)
	if err != nil {
		return "", "", nil, err
	}
	if parent, err = here.RemoteMain(asked.dist); err != nil {
		return "", "", nil, err
	}
	if parent != "" {
		if _, err = here.Git(
			"fetch", "-q", "--", asked.dist, "refs/heads/main",
		); err != nil {
			return "", "", nil, err
		}
	}
	return tree, parent, left, nil
}

// Difference is what a release would change on dist.
type Difference struct {
	tree   string   // the flat tree this branch would send
	parent string   // dist's main, empty when dist has nothing yet
	stat   string   // one line a file: the shape of the change
	patch  string   // the whole unified diff
	same   bool     // dist already has this tree, so a release is a no-op
	left   []string // the working lists the release leaves out
	hits   []sweep.Hit
}

// Tree is the flat tree this branch would send.
func (diff Difference) Tree() string { return diff.tree }

// Parent is dist's main, empty when dist has nothing yet.
func (diff Difference) Parent() string { return diff.parent }

// Stat is one line a file: the shape of the change.
func (diff Difference) Stat() string { return diff.stat }

// Patch is the whole unified diff.
func (diff Difference) Patch() string { return diff.patch }

// Same is whether dist already has this tree, so a release is a no-op.
func (diff Difference) Same() bool { return diff.same }

// Left is the working lists the release leaves out by its built-in
// rule, sorted: any file named todo or remaining, with or without an
// extension, in any case, at any depth.
func (diff Difference) Left() []string { return diff.left }

// Hits is what the sweep found, which a diff reports instead of
// refusing.
func (diff Difference) Hits() []sweep.Hit { return diff.hits }

// Diff shows what a push would change on dist. it reports sweep hits
// instead of refusing.
func Diff(here repo.Repo, asked Options) (*Difference, error) {
	if err := CheckGitEnvironment(); err != nil {
		return nil, err
	}
	tree, parent, left, err := plan(here, asked)
	if err != nil {
		return nil, err
	}
	from := parent
	if from == "" {
		// the empty tree is asked of git rather than typed from memory.
		if from, err = here.Git(
			"hash-object", "-t", "tree", os.DevNull,
		); err != nil {
			return nil, err
		}
	} else if had, _ := here.Tree(parent); had == tree {
		same := NewDifference(tree, parent, "", "", true, nil, left)
		return &same, nil
	}
	stat, err := here.Git("diff", "--stat", from, tree)
	if err != nil {
		return nil, err
	}
	patch, err := here.Git("diff", from, tree)
	if err != nil {
		return nil, err
	}
	hits, err := sweep.TreeAndExcept(
		here, tree, asked.never, asked.author, asked.allow, nil, asked.excludeExact,
		asked.exclude...,
	)
	if err != nil {
		return nil, err
	}
	diff := NewDifference(tree, parent, stat, patch, false, hits, left)
	return &diff, nil
}

// NewDifference is the difference between dist, whose main is parent
// (empty when dist has nothing yet), and tree: its stat, its patch and the
// sweep's hits. same is that dist already has the tree. left is the
// working lists the release leaves out.
func NewDifference(tree, parent, stat, patch string, same bool,
	hits []sweep.Hit, left []string) Difference {
	return Difference{tree: tree, parent: parent, stat: stat, patch: patch,
		same: same, hits: hits, left: left}
}

// Preflight sweeps the flat release tree before the project's checks.
// Prepare rebuilds and sweeps the release again before keeping its ref.
func Preflight(here repo.Repo, asked Options) error {
	if err := CheckGitEnvironment(); err != nil {
		return err
	}
	if err := preparable(here, asked); err != nil {
		return err
	}
	tree, _, err := releaseTree(here, asked)
	if err != nil {
		return err
	}
	return refuseRelease(here, asked, tree)
}

// Prepare makes the release commit and keeps it at ref(tag) for its push.
// the carried file, if any, is put in its tree before the commit. it
// refuses if the sweep finds anything.
func Prepare(here repo.Repo, asked Options) (*Result, error) {
	if err := CheckGitEnvironment(); err != nil {
		return nil, err
	}
	var res Result
	if err := preparable(here, asked); err != nil {
		return nil, err
	}
	tree, current, _, err := plan(here, asked)
	if err == nil {
		tree, err = withCarried(here, asked, tree)
	}
	if err != nil {
		return nil, err
	}
	res.tree, res.parent = tree, current
	if err := flatCommit(here, asked, &res); err != nil {
		return nil, err
	}
	if err := refuseRelease(here, asked, res.commit); err != nil {
		return nil, err
	}
	_, err = here.Git("update-ref", ref(asked.tag), res.commit)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// preparable checks for a tag, never-words and a clean tree.
func preparable(here repo.Repo, asked Options) error {
	if asked.tag == "" {
		return fmt.Errorf("a release needs a tag: game release v0.3.0")
	}
	if asked.never.Empty() {
		return errNoNeverWords
	}
	clean, err := fingerprint.Clean(here)
	if err != nil {
		return err
	}
	if !clean {
		return fmt.Errorf(
			"the tree is dirty; commit first, to the road",
		)
	}
	return nil
}

// flatCommit makes the release commit. it reuses dist's main if that holds
// the tree, else commits the tree on top of it, and checks the result.
func flatCommit(here repo.Repo, asked Options, res *Result) error {
	commit, skipped, err := flat(here, asked, res.tree, res.parent)
	if err != nil {
		return err
	}
	res.commit, res.skipped = commit, skipped
	if have, err := here.Tree(res.commit); err != nil || have != res.tree {
		return fmt.Errorf(
			"the flat tree does not match HEAD: %s vs %s",
			have,
			res.tree,
		)
	}
	return nil
}

// flat is the commit of a tree on top of parent, which is dist's main. It
// also says whether the commit is dist's own, which is reused when it
// holds the tree. Release and stack cut their commits this way. The
// message is the project and the tag.
func flat(
	here repo.Repo, asked Options, tree, parent string,
) (string, bool, error) {
	args := []string{"commit-tree", tree}
	if parent != "" {
		if have, _ := here.Tree(parent); have == tree {
			return parent, true, nil
		}
		args = append(args, "-p", parent)
	}
	made, err := here.GitIn(message(asked.name, asked.tag)+"\n", args...)
	return made, false, err
}

// refuseRelease sweeps the release tree and looks for the setting values.
// any hit refuses the release. the history is not swept: the release is
// one flat commit, so the road's history never leaves.
func refuseRelease(here repo.Repo, asked Options, rev string) error {
	hits, err := swept(here, rev, asked, asked.allow, asked.exclude)
	if err != nil {
		return err
	}
	if count.Positive(len(hits)) {
		return fmt.Errorf("refused: %s", describe(hits))
	}
	return nil
}

// swept checks the release's tree and settings in the same traversal.
// Settings are checked even in files excluded from the sweep.
func swept(here repo.Repo, rev string, asked Options, allow map[string][]string,
	exclude []string) ([]sweep.Hit, error) {
	held := &holding{values: asked.values}
	var visit func(string, string) error
	if count.Positive(len(asked.values)) {
		visit = held.file
	}
	treeHits, err := sweep.TreeAndExcept(
		here, rev, asked.never, asked.author, allow, visit,
		asked.excludeExact, exclude...)
	if err != nil {
		return nil, err
	}
	return append(treeHits, held.hits...), nil
}

// holding is a search of a tree for the setting values, and what it
// has found so far.
type holding struct {
	values []string
	hits   []sweep.Hit
}

// file reads one file's body for any of the values.
func (held *holding) file(file, body string) error {
	for _, value := range held.values {
		if value != "" && strings.Contains(body, value) {
			held.hits = append(held.hits, sweep.Found(
				"a setting's value", file))
			return nil
		}
	}
	return nil
}

// Guard is the environment a push to dist carries. the pre-push hook lets it
// through.
const Guard = "GAME_RELEASE_PUSH=1"

// Push sends a release's commit and tag to dist in one atomic push. It
// refuses if dist's main has changed since the release was prepared. It
// refuses a dist that cannot take both refs at once. It refuses when this
// repository has a tag of that name and leaves that tag as it is.
//
// It also refuses a dist that already has the tag, or the branch, before
// it makes a tag.
func Push(here repo.Repo, asked Options) (*Result, error) {
	if err := rejectGitRedirects(); err != nil {
		return nil, err
	}
	if _, err := here.ReleaseDestination(asked.dist); err != nil {
		return nil, err
	}
	var res Result
	if asked.signed {
		if err := signable(here); err != nil {
			return nil, err
		}
	}
	commit, refs, err := unmoved(here, asked)
	if err != nil {
		return nil, err
	}
	res.commit = commit
	res.skipped = refs.Main() == commit
	if res.skipped && asked.branch != "" {
		return &res, nil
	}
	if err := distFree(asked, refs, commit); err != nil {
		return nil, err
	}
	held := tagged(refs, commit)
	if held && res.skipped {
		return &res, nil
	}
	tagObject := ""
	if !held {
		if err := tagFree(here, asked.tag); err != nil {
			return nil, err
		}
		tagObject, err = privateTag(here, asked, commit)
		if err != nil {
			return nil, err
		}
	}
	args := pushArgs(asked, commit, res.skipped, held, refs.Main(), tagObject)
	if _, err = here.GitEnv([]string{Guard}, args...); err != nil {
		return nil, err
	}
	return &res, nil
}

// tagKind is the flag git makes the tag with: annotated, or signed.
func tagKind(asked Options) string {
	if asked.signed {
		return "-s"
	}
	return "-a"
}

// pushArgs are the words of the git push: the plan of a dry run names the
// same ones.
func pushArgs(asked Options, commit string, skipped, held bool,
	main, tagObject string) []string {
	args := []string{"push", "--atomic"}
	if asked.branch != "" {
		args = append(args, "--force-with-lease=refs/heads/"+asked.branch+":")
	} else if !skipped {
		args = append(args, "--force-with-lease=refs/heads/main:"+main)
	}
	if !held {
		args = append(args, "--force-with-lease=refs/tags/"+asked.tag+":")
	}
	args = append(args, "--", asked.dist)
	return append(args, pushed(asked, commit, skipped, held, tagObject)...)
}

// unmoved is the prepared release's commit and dist's refs now, in one
// read, refusing a release not prepared and a dist whose main has moved
// since: it is to be at the commit or at its parent. An empty main is
// accepted only when the prepared commit has no parent.
func unmoved(here repo.Repo, asked Options) (commit string,
	refs *repo.DistRefs, err error) {
	commit, err = prepared(here, asked.tag)
	if err != nil {
		return "", nil, err
	}
	refs, err = here.RemoteRefs(asked.dist, asked.tag, asked.branch)
	if err != nil {
		return "", nil, err
	}
	if err := moved(here, asked.tag, commit, refs.Main()); err != nil {
		return "", nil, err
	}
	return commit, refs, nil
}

// tagged is whether dist's tag is already at this release's commit: a
// push with --pr sent it with the branch, so it is this release's own
// and is not made or sent again.
func tagged(refs *repo.DistRefs, commit string) bool {
	return refs.Tag() != "" && refs.Tag() == commit
}

// distFree refuses a tag, or with a branch asked for a branch, that dist
// already has. the atomic push would fail on either, so this says so
// first, in plain words, before a tag is made here. a tag at the
// release's own commit is this release's, and is not refused.
func distFree(asked Options, refs *repo.DistRefs, commit string) error {
	tagged, branched := refs.Tag(), refs.Branch()
	if tagged != "" && tagged != commit {
		at := repo.Short(tagged)
		return fmt.Errorf("dist already has the tag %s (at %s): game "+
			"does not replace a tag on dist; use a new tag, or "+
			"delete %s on dist if it is a mistake, then push again",
			asked.tag, at, asked.tag)
	}
	if asked.branch != "" && branched != "" {
		at := repo.Short(branched)
		return fmt.Errorf("dist already has the branch %s (at %s): "+
			"game does not overwrite a branch on dist; merge or "+
			"delete it there, or use a new tag, then push again",
			asked.branch, at)
	}
	return nil
}

// prepared is the commit of the prepared release at tag, or why there is
// none.
func prepared(here repo.Repo, tag string) (string, error) {
	commit, err := here.Git("rev-parse", "--verify", "-q", ref(tag))
	if err != nil || commit == "" {
		return "", fmt.Errorf(
			"no prepared release %s; run game release %s first",
			tag, tag)
	}
	return commit, nil
}

// moved refuses a dist whose main is neither the prepared commit nor its
// parent. An empty main matches only a root commit.
func moved(here repo.Repo, tag, commit, current string) error {
	ancestry, err := here.Git("rev-list", "--parents", "--max-count=1", commit)
	if err != nil {
		return fmt.Errorf("reading prepared release parent: %w", err)
	}
	fields := strings.Fields(ancestry)
	if len(fields) == 0 || fields[0] != commit {
		return fmt.Errorf("cannot identify prepared release parent")
	}
	parent := ""
	if len(fields) > 1 {
		parent = fields[1]
	}
	if current != commit && current != parent {
		return fmt.Errorf("dist's main moved since %s was "+
			"prepared; run game release %s again", tag, tag)
	}
	return nil
}

// pushed is the refs a push sends: the tag unless dist holds it at the
// commit already, and the commit onto the branch asked for, or onto main
// unless main holds it already.
func pushed(asked Options, commit string, skipped, held bool,
	tagObject string) []string {
	refs := []string{}
	if !held {
		refs = append(refs, tagObject+":refs/tags/"+asked.tag)
	}
	switch {
	case asked.branch != "":
		onto := commit + ":refs/heads/" + asked.branch
		refs = append([]string{onto}, refs...)
	case !skipped:
		refs = append([]string{commit + ":refs/heads/main"}, refs...)
	}
	return refs
}

// signable refuses a signed push when git has no signing key to use,
// and says what to set. The key is the caller's own git setting.
func signable(here repo.Repo) error {
	key, err := here.Git("config", "--get", "user.signingkey")
	if err == nil && key != "" {
		return nil
	}
	return fmt.Errorf("--sign needs a signing key and git has none: " +
		"set user.signingkey, and gpg.format ssh for an ssh key, " +
		"then push again")
}

// tagFree refuses a tag name this repository already has. The private
// tag operation never replaces or removes that local tag.
func tagFree(here repo.Repo, tag string) error {
	if _, err := here.Git("rev-parse", "--verify", "-q",
		"refs/tags/"+tag); err != nil {
		return nil
	}
	return fmt.Errorf(
		"tag %s is already in this repository, and is not game's to "+
			"replace; move or delete it, then push again", tag)
}

// describe is hits as one line a person can act on.
func describe(hits []sweep.Hit) string {
	parts := make([]string, count.Nothing, len(hits))
	for _, hit := range hits {
		parts = append(parts, hit.String())
	}
	return strings.Join(parts, "; ")
}

// Qualifying is the options with who a stack is shown to: a function
// asked about the stack once it is assembled and swept, and before its
// ref is written. Any error from it refuses the stack. The ref an earlier
// stack left at the same tag stays as it was.
func (asked Options) Qualifying(qualifier func(Stacked) error) Options {
	asked.qualifier = qualifier
	return asked
}
