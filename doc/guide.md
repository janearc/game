# game: a guide

game is a project runner and release tool for people who work with agents. it
builds and tests Go projects, coordinates shared machines, and helps a release
manager take work from many branches to a clean release.

this guide starts with a fresh clone, then follows one project through a
working day and a release. commands run in a terminal; names and paths in
examples are yours to change.

this guide describes the 0.5 development tree. game still uses the Git
executable for several operations, including branch merging and release.
previewing a merge does not guarantee that a later merge will be clean.

## the shape of the work

```text
agent branches ──merge──> release candidate ──prepare──> release commit
      │                        │                              │
      └──── working road ──────┘                       release dist
```

the **road** is where day-to-day branches and their commits live. the
**dist** is where game publishes a release as one new commit, without the
road's individual commits. they can be local repositories or remote URLs.
the dist is optional until you want to prepare a release.

`origin` is a Git remote in your checkout. it is not necessarily the road
in your game config. `game ready` reads `origin`; `game push` and `game
pull` use the road selected by game. make sure they point where you expect.

## what you need

- Go 1.27.4 or newer, as named by this tree's `go.mod`.
- Git on your PATH. `game ready` also needs Git's `merge-tree --write-tree`.
- access to download Go modules on the first build, unless they are cached.
- access and credentials for any road or dist you choose to contact.

some optional work has its own tools. for example, `game release push --pr`
uses GitHub's `gh` command. a normal build does not need `gh`, a Makefile,
or a bootstrap script.

## get it and build it

install the latest release with Go:

```sh
go install github.com/janearc/game/cmd/game@latest
```

put `$(go env GOPATH)/bin` on your PATH, or `$(go env GOBIN)` if `GOBIN` is
set. this binary can run game, but has no configured never-words list: its
`game sweep` cannot report a clean tree, and it cannot prepare a release.

for a stamped build with your own list, clone the source and build game from
it:

```sh
git clone https://github.com/janearc/game.git
cd game
GOWORK=off go build -o bin/game ./cmd/game
bin/game --help
bin/game build
bin/game install
```

`GOWORK=off` keeps a parent Go workspace from changing the first build. the
first binary is enough to run game. `game build` rebuilds and stamps it with
its source commit; `game --age` helps identify the build later. without a
configured never-words list, a fresh build works but cannot prepare a release.

[set that up and rebuild](getting-started.md#2-game-config) before using it to
release a project.

In Game’s own module, or outside a Go module, install copies the running
binary to `~/.local/bin/game`, replacing an
existing file there. put `~/.local/bin` on your PATH.

`--dir DIR` chooses
another directory; `GAME_INSTALL_DIR` supplies the default when `--dir`
is absent.

In another Go module, install copies each previously built
`bin/NAME` for the directories under `cmd/`. Run `game build` first.

A missing binary stops installation during preflight. A later I/O
error can leave earlier commands installed.

```sh
bin/game install --dir "$HOME/bin"
"$HOME/bin/game" --age
```

a downloaded source archive can build too. use a Git clone when you need
the commit stamp or want to release. if your executable is named `game5`,
use that name in these examples.

`game build --unattended` skips a configured `pre-build` target and says it
did so. use it on a machine that cannot run that target, such as a hosted
runner without the project's sources.

it sets `GAME_UNATTENDED` for nested
game builds, which also skip `pre-build`; a nonempty `GAME_UNATTENDED` in
the environment has the same effect. checks in the skipped target do not run.

### build signatures

`game --who` checks a detached SSH signature on the running executable.
That is separate from a signed Git commit or release tag. A plain `go build`
can record the commit in Go's build information, but it does not add game's
builder and session stamps; `game build` adds those stamps.

The builder stamp uses the first valid session in
`CLAUDE_CODE_SESSION_ID`, `CODEX_THREAD_ID`, then `KEEL_SID`. A shell
without one is recorded as no session.

When building Game itself, `game build` also signs the finished binary if
Git has `gpg.format ssh` and `user.signingkey` configured. It uses
`ssh-keygen` and the SSH agent for a public key, so an agent such as
1Password can ask you to approve the signature.

Git's custom
`gpg.ssh.program` is not used for this build signature. The signature is
verified against the configured key before the binary and signature replace
the previous pair. A signing failure stops the build and keeps that pair.

With no configured SSH key the build says it is unsigned and still succeeds.
If an existing signature verifies against the new binary and the configured
key, Game reuses it without another approval. Changed bytes, a changed key,
or a damaged signature require a fresh signature.

To check a signature, add a trusted Ed25519 public key to
`~/.config/pzm/config` as `signer NAME :: PUBLIC_KEY`, replacing `NAME` and
`PUBLIC_KEY` with the signer's name and the full `ssh-ed25519` public key
line. This config says which key to trust; it does not sign a binary.

To sign
one yourself, choose the corresponding private key and run:

```sh
ssh-keygen -Y sign -n build -f /path/to/your/key bin/game
bin/game --who
```

The signature is written beside the binary as `bin/game.sig`. A plain
`go build` can leave an older file in place with a stale signature.

When
signing manually again,
`ssh-keygen` asks before overwriting an existing `.sig`; without an answer,
it can leave the old signature even when it exits successfully.

Check the
prompt and run `--who` to verify the result. A binary's own `--who` is a
convenience, not independent proof that it is trustworthy.

`game install` copies a signature beside the installed binary when one is
present. Installing an unsigned binary removes the destination's old
signature; it belonged to the binary being replaced. Copying a signature
does not verify it.

## tell game about a project

a project can build and test without a configured road. for pushing or
releasing, give it a name and tell your own game config where it goes.
for example, put this in the project's `.game`:

```text
name example
game 0.5.0
```

in `~/.config/game/config`, name the matching project and your actual
repositories. replace both example paths; they must exist and be accessible.

```text
project example
    road ~/roads/example.git
    dist ~/dists/example.git
```

```sh
game trees
```

`trees` shows where this project resolves. `.game` travels with the project;
the personal config holds your remote choices. `GAME_HOME` lets an agent use a
separate configuration home: Game reads its personal config at
`$GAME_HOME/.config/game/config` when that variable is set.

the full configuration example covers the never-words list and several roads.
see [getting started](getting-started.md#2-game-config).

Game 0.5 can also read `.game5/`. it reads `.game` first and then
`.game5/`, whose values take precedence where both say the same thing.
see [the directory layout](game5-directory.md) and
[`game convert`](game5-convert.md) before converting a project.

To keep Game's two original project files off the dist, write
`project example quiet` in your personal config. Game omits `.game` and
`.mutants` from that project's release and skips those exact files when
sweeping.

`.game5/` remains included and swept unless you separately configure it.

## build and check a change

```sh
game build
game check
game status
game test -- ./internal/config
```

`build` puts the project's commands in `bin/`. `check` formats Go files
in place, then runs vet and tests. `status` reports whether recorded test
evidence is current; it does not run the tests.

`game test --` passes the following arguments to `go test` while holding the
shared tests lane.

`game check --stale` can limit work to packages game considers stale. its
keys are advice about recorded inputs, not proof that every external input
is unchanged. run the full check when you need the full check. see
[status and evidence](game5-status.md) for the limits.

```sh
game lint --look
game sweep
game mutants
```

lint applies the configured rules. sweep checks for things that should not
ship, such as configured never-words and paths.

both take `--since REV`, to check a push in seconds. `game lint --since
origin/main` reads only the files added or modified between that revision
and HEAD, and runs staticcheck only on the packages that hold a changed go
file.

`game sweep --since origin/main` reads only those files of the tree it
sweeps. a file deleted since REV is not read. a revision git cannot find
is refused, by name. without `--since` nothing changes.

`game mutants` is the command for the mutation run, and it takes no flags
to do the right thing: it measures each package's suite and gives its
mutants the time that needs, sizes its workers from the machine, and files
every outcome as it finishes.

stop it, or lose it, and run `game mutants` again: it reuses every outcome
whose key holds, says `reused N, running M`, and runs only the rest. that
is how a run of many hours is done across nights.

flags narrow it (`--package planet`, `--only REGEXP`) or override it
(`--workers`, `--timeout`). `game mutants --bench` estimates a run without
changing source. details are in [mutation testing](game5-mutants.md).

## share a machine

```sh
game lanes
game lane gpu -- ./bin/render
```

lanes coordinate cooperating Game processes on one machine. a command that
needs a busy lane waits and says what it is waiting for. `game lanes` shows
the queues; the second command runs a renderer while holding a GPU lane. there
are separate tests, mutants and GPU queues.

these are coordination, not an OS sandbox, and processes outside Game can
still use the machine. [lanes and their ordering](../operation.md#the-lanes)
explains waiting, limits and recovery.

## find the branches that are ready

say you keep `rc-1.2.3` as a local release candidate. teams push branches
to `origin`, and you want to see which contain other branches and what
will merge into that RC.

```sh
game ready
game ready rc-1.2.3
game ready --all
```

`game ready` compares with the current local branch; name another local
branch to choose it instead. Game fetches origin's branch tips into a
temporary repository and compares them with local branches.

By default it
shows origin tips with commits outside the chosen branch, including local
aliases at the same tip. `--all` includes local-only tips and those already
in the chosen branch.

It prints commit IDs and nests a contained branch under
the branch that contains it. Equal tips share a line. An origin branch with no
local branch of the same name is labeled. When more than one branch contains a
tip, an `also contains` reference names it without repeating the whole line.

Each tip is reported as clean, conflicting with named paths, or unknown.
With `--all`, tips already in the RC are labeled too. `--dry-run` does not
fetch or preview branches; it explains how to run the preview.

for example, this is the shape of two lines in a view; the commit IDs are
illustrative placeholders:

```text
refs/remotes/origin/feature-foo (no local branch of this name) <foo>: clean
  refs/remotes/origin/feature-bar (no local branch of this name) <bar>: clean
```

the indent says `feature-foo` contains `feature-bar`, not the other way
around. each line would show the full commit ID in place of the placeholder.

this view is pinned to the commits it prints, not a promise about future
branch tips. each preview is independent against the same RC: two branches
that are individually clean can conflict after you merge the first. run
`ready` again after the RC changes.

shallow or incomplete history, merge configuration, attributes or an
inaccessible origin can make the answer unknown. the temporary fetch uses
normal global Git credentials and SSH agent access; it does not copy
repository-local credential and transport settings.

`ready` does not merge, push, or update your checkout's refs.

## bring a branch into the candidate

`game merge` takes a **local branch name**. if the team branch exists only
on origin, fetch it and make a local branch first. this example assumes you
do not already have a local `team/feature` branch:

```sh
git fetch origin
git switch -c team/feature --track origin/team/feature
git switch rc-1.2.3
game merge team/feature
```

check the fetched commit before merging if the team has continued to push.
merge requires a clean tree and an attached branch. it fast-forwards when
possible and makes a merge commit when needed. a conflict leaves Git's merge
in progress and the conflicting files in the tree.

inspect and resolve those files, stage the resolutions, then run
`game merge --continue`; or use `game merge --abort` to abandon the merge.
to sign the finished merge commit, use `game merge --continue --sign`.
Game currently calls Git for these operations.

For a text conflict, `game resolve PATH` can help prepare a candidate in the
terminal. `>` chooses HEAD for a hunk; `<` chooses the incoming side. It saves
a private candidate without changing the checkout or Git index. You must
inspect it, apply the intended result and stage the file yourself.

[Resolving a conflict](resolve.md) covers the keys and limitations.

```sh
game check
game push
```

`push` sends the current branch to the selected road. tell your teams which
branch and commit you pushed so they can update their work. `game pull`
fetches the current branch from that road and fast-forwards only; it refuses
divergence. pull and merge both require a clean tree and attached branch.

## when your branch and the road have diverged

`game pull preview` (also `game pull --preview`) compares the current branch
with the same-named branch on the selected road.

It fetches into a temporary
repository and prints both full commit IDs, the ahead/behind counts, and
whether the merge looks clean,
has conflicts, or is unknown. It does not update your checkout or its refs.

The preview prints a command like this, with actual commit IDs in place of
the placeholders:

```sh
game pull merge --expect ROAD_COMMIT --expect-head LOCAL_COMMIT
```

`--sign` is optional; it signs a new merge commit with your Git signing key.
A fast-forward creates no new commit to sign. Game fetches the road again and
refuses if either pinned commit has moved; preview again in that case.

Without
the two pins, `game pull merge` explicitly merges the road tip it fetches at
that moment. It does not push.

If the merge stops on conflicts, resolve and stage them, then use
`game merge --continue --sign` to finish with a signed commit. The original
`--sign` request does not automatically carry through conflict resolution.
Use `game merge --abort` to abandon the merge instead.

Preview can be unknown
for shallow history, merge attributes, or other settings it cannot safely
predict; an unknown result is not a clean merge.

## prepare and publish the release

when the candidate is tested and committed, prepare the version:

```sh
game release diff v1.2.3
game release v1.2.3
game release push v1.2.3 --publish --dry-run
```

`diff` compares the committed HEAD tree with the dist, not uncommitted edits.
`release` runs its checks and prepares one flat commit under a local release
ref; it does **not** publish.

Go may reuse successful package tests from its own cache, so edits to docs
and some comments can leave test results reusable. Go reruns tests when the
test build, applicable flags, or inputs it records change.

Go reports
reused results as `(cached)`. Coverage floors still apply, and configured
test targets still run their commands.

Use
`game release TAG --fresh` or `game release stack TAG --fresh` when the tests
depend on services, subprocess inputs, files outside the module, or
environment variables read during package initialization.

Preparation can install a pre-push hook, format Go files and write test or
build evidence before checking that the tree is clean, so it is not a
read-only preview. the dry run checks the proposed push and reports the writes
it would make. it can read the dist but does not send the release.

read the plan before publishing.

```sh
game release push v1.2.3 --publish
```

this pushes the prepared commit and tag to the selected dist. `--publish`
is required for a non-local dist. `--pr` instead pushes a release branch
and opens a GitHub pull request; it requires `gh` and a GitHub dist.

signing
is optional with `--sign` and your Git signing configuration. Game requires
one push destination that matches the read destination; `--pr` uses that
destination to choose the GitHub repository.

Keep Git configuration stable
during the operation.

preparation needs a clean tree, the configured dist and a Game binary built
with never-words. it can stop on checks or a sweep finding. a push can have
succeeded even if its response was lost; inspect the dist before retrying.
see [release details and recovery](maintainers.md#a-release-step-by-step).

publishing the dist does not merge the RC into the road's `main` or create
the next RC. those remain separate road operations. agree on the resulting
road history with your teams, then make the next candidate from the road
branch you intend to use.

## run a long job and record its time

```sh
game run --measure ./measurements render -- --quality final
```

`render` must be a run named by this project's configuration. the words after
`--` go to its last step. the measurement directory gets a private JSONL file
with per-step elapsed wall time and the operating system's CPU time for the
waited-for child, when available.

it does not yet measure GPU, memory, power, full process trees or cost. a
missing value is not zero. [measuring a run](run-measurement.md) explains
partial records and failures.

## where next

- [documentation map](index.md): choose a guide, reference or design note.
- [getting started](getting-started.md): configuration, hooks and pairing.
- [game for maintainers](maintainers.md): release gates and recovery.
- [operation](../operation.md): lanes, isolation and never-words.
- `game --help` and `game VERB --help`: the commands in your installed build.
- `game --agent-help` (also `game --help-claude`): a self-contained briefing
  for an agent working in a Game project.
