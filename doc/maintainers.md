# game for maintainers

## you're busy. here's the flow

```sh
# clone an existing road and configure the project and dist as described
# in the guide; replace this path and the branch names with yours
$ git clone path/to/reponame-road.git reponame
$ cd reponame

# get a branch for your release candidate
$ git checkout -b rc-v1.2.3
# [ ... you commit, agents commit ... ]

# pull in the branches & merge
$ git fetch origin
$ git merge origin/agentname/branchname

# run tests
$ game check --cover

# lints and post-lint, pre-release checks
$ game lint
$ game sweep

# now you're ready to release to your dist, presumably github
$ game release v1.2.3
$ git show --root -p refs/game/release/v1.2.3
$ game release push v1.2.3 --publish --dry-run
$ game release push v1.2.3 --publish
```

`--publish` confirms a push outside this machine; add `--sign` if you want
to sign the tag. `game check` formats files in place. commit any changes it
leaves before preparing the release.

the installed game needs a baked
never-words list to pass sweep and prepare a release; see
[first-time setup](getting-started.md#2-game-config) and
[project configuration](guide.md#tell-game-about-a-project).

## longer docs for the curious

[getting started](getting-started.md) takes a project from configuration to
its first release.

this is what comes after: keeping a project on game, release after
release. each part is something game does that you cannot see from the
verbs, with the command that shows it.

## the road is the source; the dist is releases

a local road, a path, takes every commit. a remote road, a url such as a
private repository on GitHub, takes only main and the rc branches, as
rc-v0.1.13: `game push` refuses any other branch there.

the dist takes only releases: `game release`
prepares a flat commit on the dist's main without the road's working
history. if the released tree already matches the dist's main, game reuses
that commit instead of making another.

    game trees                  the road and the dist this tree pushes to
    game history                the latest release on the dist and the
                                last three commits here, and who made
                                each

the dist contains the released source, but its commits do not preserve the
road's working history. branch from the road. a fix found in a release is
made on the road and released again.

`game pull` and `game merge` use git for the working-tree update. the go-git
version game carries only supports fast-forward merges, and its pull changes
HEAD before the worktree reset can report an error.

moving these verbs to the library needs a way to keep the branch, index and
working tree consistent on failure. pull keeps its fetched commit under a
temporary ref, so another fetch cannot change what it merges.

## where a stack's members come from

a `stack NAME REF` line in `.game` says which member and which ref, and
nothing of where it is fetched from. that is the `dist` line of the
member's `project NAME` block in the config of whoever runs game, or its
`road` line with `--from road`.

so two people's configs can send the same line to different places.

    game trees                  each member, where it resolves for dist
                                and for road, or why it does not
    game build stack --from road

a member whose block has no dist refuses `game build stack` with "no dist
for NAME". give the block a dist, or build `--from road`.

## how a stack build places its members

`game build stack` clones every member at its ref and lays its patches
before it builds any. it then writes `bin/stack/go.work` over the members
placed, the same go.work `game release stack` writes.

it holds each member's modules, the highest go line and toolchain line
among them, and a replace for each sibling a member asks for by version.
go finds it from each member's directory, so each member builds against
the others' clones.

a go.work that cannot be written, or that would use a module twice, fails
every member placed, and says why. a stack with no go module has none, and
an old one is taken away. `--here` writes none: an assembled stack carries
the go.work release wrote for it.

one at a time, the first member in the stack's order that failed, placed
or built, stops the run; the members after it were placed and are not
built.

## what a stack build says of size

after its table, `game build stack` says one row for each member: the
lines of the files git tracks there, as they are on disk (go code, go
tests, markdown, and all text), and the ratio of tests to code.

the row also has the share of statements the member's tests ran, and the
o200k tokens of its text. the last row is the total.

the coverage is the member's own, from the tests its `game verify` ran;
nothing runs twice. a member that said none has a dash.

the tokens are o200k_base's, counted with a vocabulary built into game, so
no count uses the network. Claude's vocabulary is not published: for
Claude they are a proxy.

the table is kept in `bin/stack/sizes.txt`, and each file's tokens in
`bin/stack/tokens.txt`. a build is not failed by a member that could not
be sized: its row says why.

## which game a project needs

    game 0.5.0                  in .game: this game or a newer one
    game --age                  the commit this game was built from, and
                                how long ago

an older game refuses every verb that reads `.game`, says what the line
asks for and what it is, and how to get a newer one.

a game knows its release when `go install` fetched it at one, or when
game built it at a commit a release tag is on. any other game, built
from a branch, runs, and says nothing.

to pin one exact version instead, use go's own `tool` line:

    go get -tool github.com/janearc/game/cmd/game@v0.4.6
    go tool game check

the `game` line asks for at least a version of the game on your PATH. the
`tool` line pins one that go builds. pin with the tool line; refuse an
old game with the `game` line. replace the example version with the release
you need.

a fresh tool build has no baked never-words list, so use your
configured, stamped Game binary for sweep and release.

## .mutants names lines whole

an equivalent mutant, a change that makes no difference, is kept in
`.mutants` as the line before the change and the line after it, with its
function and why:

    a/b.go f: n < max // the cap => n <= max // the cap :: why

the line is matched whole, its comment too. edit the comment on such a
line, or rename its function, and the entry no longer names any change in
the source: the mutant comes back as a survivor, and the entry is stale.

    game mutants --bench        each suite unchanged, and every stale
                                line in .mutants, without mutating

a stale line is part of `game mutants`' exit code. when you change a line
`.mutants` names, change the entry with it, in the same commit.

## omit and exclude

    omit testdata/leaks/        left out of every release
    exclude testdata/leaks/     left alone by the sweep

a release is HEAD without its `omit` paths, and the release's sweep reads
only what is released, so an omitted path is never swept there. `game
sweep` on the road reads HEAD, all of it but the `exclude` paths. lint
leaves out testdata of its own accord.

a path wants both when a release must not ship it and the road's sweep
must not flag it: test data that holds a planted path or never-word, for
instance.

## settings below the top

a folder can have its own `.game` or `.game5/` for commands run there.
a release reads settings at the repository top. nested `omit`, `exclude`
and `sweep allow` settings do not change what the release ships or scans.

`game release TAG` and `game release stack TAG` refuse uncovered nested
settings before the checks run. `game release diff` names them as
`would be refused:` and continues to show the diff. for example:

    refused: searches/x/.game5/omissions/paths.game: omit reports:
    a release reads only the top's .game and .game5; say there:
    omit searches/x/reports

say the corresponding line in the top's `.game` or `.game5/`, with its path
relative to the top, or remove the nested setting. an omitted path covers a
nested omit at that path or below it; patterns are not expanded for this
comparison. a top-level exclude covers the matching sweep prefix.

a top-level sweep allowance covers the same kinds on the same file. an omit
also covers excludes and allowances for what the release leaves out.

Game inspects nested `.game` files and regular `.game` files under a nested
`.game5/` that HEAD holds. It uses each directory's usual folder and variable
rules.

It ignores settings under a folder the release omits, and skips
`.game5/testing/`, `.game5/metrics/`, unknown settings folders and symlinks as
the `.game5/` reader does. Untracked stack checkouts under `bin/stack/` are
not in HEAD and are not inspected.

A malformed inspected file stops the release and diff; fix it or omit its
containing folder.

## a release, step by step

    game release v0.5.0         checks, then prepares the release commit
    git show --root -p refs/game/release/v0.5.0
                                inspect the prepared commit and patch
    game release push v0.5.0 --publish --dry-run
                                preview the push without writing
    game release push v0.5.0 --publish
                                sends it to the dist

`game release diff TAG` previews a release from the current HEAD and
settings against the current dist; it does not read the prepared ref. if
either has changed after preparation, the preview can differ from what
`release push` sends. inspect the prepared ref as above before pushing.

`game release TAG` checks, among other things:

- the game itself was built by game, so it can say which commit it is
- the tree holds no claim (`game unstick` first)
- the project's block has a dist: "nowhere for a release to go"
- the guard: Game installs its pre-push hook when it can. An existing
  non-Game hook is left alone, and Game says the dist is not guarded here
- no `.game` below the top says an `omit`, `exclude` or `sweep allow`
  line the top's `.game` does not cover (above)
- the flat release tree passes the sweep before checks and test targets
- every setting `.game` needs is set
- lint at zero findings; `--i-mean-it` releases over them
- `game check`, in a Go module, and every target named `test` or
  beginning `test-`
- with `lint harden`, the harden rule over what was built
- a tag was given, and this game was built with never-words
- the tree is clean before and after the checks, and HEAD did not change.
  commit what the checks left, or what you forgot, and run it again

game uses the captured commit for the release tree and nested settings.
this detects changes still present after checks. it cannot detect a checkout
changed and restored during them, or prove that configuration read before
capture matched that commit.

then it fetches the dist's main and prepares the tree without the `omit`
paths. it makes one commit on that main as its parent, or reuses main if its
tree already matches.

it sweeps the release tree again for fixed patterns,
the never-words, the author and your config's setting values. it does not
sweep the road's history. any hit refuses the release.

the guard is a convenience, not a security boundary. it compares the push
destination with the selected dist and its current push URLs, and re-resolves
a named remote when the hook runs.

changing URL rewrite rules after the hook is installed can leave its saved
destinations stale; run game again to refresh it. different aliases can
identify the same location. an existing non-game hook is left untouched, and
Git can bypass hooks.

a commit that passes is kept at `refs/game/release/TAG` in this
repository.

what a release writes, then: the
guard, what the checks build in `bin/`, the dist's main fetched, and
that one ref. the ref can point to the existing dist commit when its tree
already matches.

`game release push TAG` checks the dist and requests an atomic push. Git's
atomic guarantee applies to one destination. Game refuses multiple push URLs
and a read destination that differs from the push destination. It compares
their resolved URLs exactly; configure one shared destination if they differ.

Git configuration can still change after that check, so keep it stable during
the release. Game creates a new annotated tag privately and pushes its object
ID without changing a local tag. It does not yet bind a reviewed prepared ref
against replacement or atomically verify refs Git considers unchanged.

Coordinate releases and inspect the destination and tag before and after
pushing.

Release commands refuse inherited Git variables that redirect repository,
worktree, index or object access, and injected Git configuration except
`maintenance.auto=false`. Remove those variables before running a release;
this check runs before release Git operations and hooks.

Signing runs from a private repository: custom signers must not depend on
the checkout working directory. Relative and empty `PATH` entries resolve from
the worktree root, or the invocation directory for a bare repository. Relative
signer and SSH key paths are refused.

On Windows, drive-relative and
root-relative `PATH` entries or source paths, and quoted `PATH`, are refused.

when it stops halfway:

- a prepare that stopped did not write a new release ref. an older
  `refs/game/release/TAG` may still exist and be pushable. inspect it with
  `git show refs/game/release/TAG`, fix the failure, and prepare successfully
  again before pushing
- a push that stopped can have reached the dist even if the response was lost.
  With `--pr`, the branch and tag can be pushed before creating the pull
  request fails. Inspect the dist's branch and tag, and the PR when
  applicable, before deciding what to retry.

  The prepared commit remains at `refs/game/release/TAG`
- "dist's main moved since TAG was prepared": someone released in
  between. run `game release TAG` again, then push
- a push whose output you lost: inspect the dist's main and tag; for
  `--pr`, inspect `release/TAG`, the tag and the pull request as well.
  `game history` alone reports the dist's main, not the release branch

## releasing a stack

a member is released before the project that requires it, and the
requirement is moved between the two. this example starts in the directory
containing sibling checkouts `celestial` and `celestial-data`:

    cd celestial && game release v0.0.8 && game release push v0.0.8 --publish
    cd ../celestial-data && go get github.com/janearc/celestial@v0.0.8
    game check && git commit -am "celestial v0.0.8"
    game release v0.3.1 && game release push v0.3.1 --publish

then the same again for what requires celestial-data, and so on up. a
project released before its member's new version is out requires the old
one, and its release says so to everyone who takes it.

## Pairing with concurrent builders

Game publishes a branch and its claim in one atomic push. The claim lives
at `refs/game/pairing`. The road must support atomic multi-ref pushes
and allow writes to that namespace. Upgrade all writers before relying
on exclusive concurrent claims.

Game still recognizes existing claims on
branches. If publication fails, the local commit can be retried with
`game push`.

## Checking patch applicability

`game patch --check-applicability NAME` refreshes the member clone in
`bin/patch/NAME` and checks that the series applies. The older spelling
`--dry` does the same work. `game patch --dry-run NAME` previews the
command without refreshing the clone.
