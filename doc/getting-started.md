# game done quick

**game was created to solve problems that arise in building software with
agents, specifically claude.**

game uses some new words. the most important you need to know as a new user
are `road` and `dist`. the *road* is a repository that is considered to be
full of cruft and will need to be cleaned somewhat before it can be published.
a repository that is clean, and is only populated with releases is called a
`dist`.

game uses git. do not overthink it.

1. clone your git repo.
2. check out a branch because you're a responsible human or agent.
3. commit your code to that branch, using git.
4. push your branch back to that repo.

that's it. you know how to use game.

but wait! i was just using git! what's game?

you are absolutely right, tiger. **for most people, using game just means
using git** and you already know how to use git.

## game done quick II: less quick

- `game check` formats Go files, runs vet and runs tests.
- `game lint` runs your configured lint rules.
- `game sweep` checks a committed tree for things which cannot ship.
- `game mutants` runs mutation tests.

when editing with an agent who is editing while you watch:
- `game stick` for the editor
- `game sticky` to follow the editor

## game for agents

lots of people use claude on their personal computer, which is fine, but this
means that everyone is kind of stuck using one set of configs. `game` prefers
`GAME_HOME` over `~/.config/game` for this reason. *if you are an agent* you
should set game home. 

# getting started with game

we built game to make coding with agents less stressful.

## install game

    go install github.com/janearc/game/cmd/game@latest

put `$(go env GOPATH)/bin` on your PATH, or `$(go env GOBIN)` if `GOBIN` is
set. this installs a game without a configured never-words list: its sweep
cannot report a clean tree, and it cannot prepare releases. to make a stamped
game with your list, build from a clone:

## build game, then let game build game

    # use git to get game
    git clone <the road, or the dist> game
    cd game
    # Go 1.27.4 or newer, and network access for the modules
    go build -o bin/game ./cmd/game

    # then you've got a working copy of game
    bin/game check
    bin/game build

    # if you would like to install
    bin/game install
    # or choose another directory
    bin/game install --dir ~/bin

    # this is an important check, we were always asking, "which build are you
    # using? mine doesn't have that."
    game --age
    game d2bb726, committed 3h ago

if you are using game that can't tell you its provenance (it will say "dirty,"
you should probably try to figure out why, and build a fresh copy).

In Game’s module, or outside a Go module, install copies the running
binary to `~/.local/bin/game`. In another Go module it copies the built
commands under `bin/` for each `cmd/NAME`. Put the installation directory
on your PATH. `GAME_INSTALL_DIR` sets another default; `--dir` takes priority.
the first `go build` is unstamped. `bin/game build` stamps the binary and
bakes the configured never-words into it. with no list, a fresh tree builds
and runs, but that game refuses to release until you configure a list and
build it again. if hashes from an earlier build remain but the list is now
missing, the build stops and leaves those hashes alone.
building from a downloaded source archive works too, but without the git
history game cannot stamp the commit; use a clone when building a game to
make releases.

## 2. game config

create `~/.config/game/config` for your personal settings. the examples
below are lines to add to that file; replace their values with your own.

    author  Ada

claude has a tendency to say 'Ada said on 09-25...' and nobody needs this. so
the sweep refuses your name in shipped files.

    words   ~/.config/game/sweep.words

create the list at that path with one word or two- or three-word name per
line. for example, you might list a place name or street name you do not
want in a release. game embeds salted hashes, not the plain words, in the
binary. the salt is embedded too, so someone with the binary can test
guesses against those hashes; do not treat them as secret.

after setting `words`, run `bin/game build` in your game clone to bake the
list into the binary, then `bin/game install` to install it. rebuild and
install again whenever the list changes.

    cover 80

the coverage floor for every project you build, as a percentage from 1 to
100. `game check` fails any Go package under it. a project's own .game may
say `cover M` with M at or above yours, and never below: game refuses a
lower M and names both numbers and both files. with no `cover` line in
either file there is no floor, and check does what it always did.

    license ~/roots/LICENSE.txt

claude is *extremely* fussy about licenses. do this for them.
in personal config this may name a file outside the project. a `license`
line supplied by the project must name a regular file committed at HEAD;
game reads that committed version for the release.

    project game
        road ~/roots/game-road.git
        dist git@github.com:you/game

the project name connects the project to its road and dist. you can build
and test without either; configure a road to push work and a dist to prepare
a release.

for a project whose game files should stay on the road, add `quiet` to
its project line:

    project game quiet
        road ~/roots/game-road.git
        dist git@github.com:you/game

for that project, releases omit `.game` and `.mutants`, and sweeps skip
those two exact paths. other paths, including `.game5/`, are still swept
and included unless separately configured. a `project` block belongs to
your personal config; it is not written in the repository's `.game`.

a block may say more than one road, and more than one dist, and `var` lines
at the top of the file save you typing the same prefix twice:

    var HOMES /srv/homes
    var JAGH https://github.com/you

    project puzzlemouth
        road $HOMES/roots/puzzlemouth-road.git
        road $HOMES/trees/you/puzzlemouth
        dist $JAGH/puzzlemouth.git

a name is letters, digits and underscores, starting with a letter. `$NAME`
and `${NAME}` are the var in any value of the same file, whether the `var`
line is above or below it. so are the values of the `author`, `name`,
`license` and `words` lines, as `$author`. `$$` is a dollar. any other `$`,
as in `_mock\.go$`, is refused by line: write `$$` for a dollar. a name
nothing defines, or a var defined twice, is refused by line.

a var in `.game` does not reach your config, and one in your config does
not reach `.game`. a `.game` that uses vars should say `game 0.5.0`.

with several roads, or several dists, game never chooses one for you and
never sends to all of them. a verb that needs one (push, stick, sticky,
unstick, build in a claimed tree, history, trees, release) uses the one
`GAME_ROAD` or `GAME_DIST` names, by number counting from 1 in the order
the block says them, or by the remote exactly as written. the verb says on
stderr which one it used. with neither set, game asks on a terminal, and
anywhere else it lists them and stops before it does anything. a stack
member whose block has several is refused, naming them: a member has one
place to come from, and a default does not change that.

you can mark one road and one dist of a block as the one to use when no
variable says. `road default PATH` and `dist default PATH` go in your
config only; a `.game` that says one is refused. the order is the
variable, then the default, then a terminal, then a refusal. the verb says
on stderr which it used, as `road: the default, /x`, and `game trees`
marks it `(default)`. the guard goes on the default dist.

`default` with no path after it is refused; write `./default` for a path
named default.

a `GAME_ROAD` or `GAME_DIST` that matches no remote is refused even when
the project has only one, so a remote you named that is not this
project's stops you instead of being ignored.

    $ GAME_ROAD=2 game push
    road: GAME_ROAD chose 2, /srv/homes/trees/you/puzzlemouth

## hooks

a `hook` line in your config runs a command after a verb has succeeded:

    hook release :: AS=$author $CLIENT say "released $name $release"

the command runs under `/bin/sh -c` in the repository. game does not read
its variables: sh does, from the environment game gives it. that is game's
own environment, every `var` of your config, and `author`, `name` and
`verb`; a release adds `release`, the tag, and `dist`, the dist pushed to.
several hooks for a verb run in the order written. `release` means a
release that was pushed, so it runs after `game release push` and not
after a prepare.

`$name` is the project's name from the repository's `.game`, so a hook
should quote it, as `"$name"`. with `--pr`, `game release push` runs the
release hook after the pull request opens.

a hook that fails, or cannot start, is said on stderr with its exit code,
and the verb still succeeded: its work has landed. a hook's output is
game's. a hook runs on your machine, so a `.game` that says one is refused.

## giving the tests longer: timeout

go stops a test binary after ten minutes. a project whose tests need
longer says so in one line of its `.game`:

    timeout 30m

game then gives `-timeout=30m` to every `go test` it starts for the
project: `game check`, `game test` and the checks a release runs. the
value is a go duration, such as `90s`, `30m` or `1h30m`, above zero. a
value that is not one, zero, or a negative one is refused by line. one
limit covers the whole project.

a `-timeout` you pass after `--` to `game test` is used instead, and game
adds none of its own. without the line game adds nothing, and go's ten
minutes stand. `-timeout` is a flag go's test cache accepts, so cached
results are still used.

## holding the machine's processors: gomaxprocs

a `gomaxprocs N` line in your config sets the Go runtime’s processor limit
for Game and its Go children. Other programs may use more processors.

    gomaxprocs 2

N is a whole number of at least 1. the line is yours: a `.game` that says
it is refused, by line, because the limit on your machine is yours to set,
in your game config. a bad N, or a second `gomaxprocs` line, is refused
by line too.

as soon as game has read your config it puts `GOMAXPROCS=N` in its own
environment, and every process it starts inherits it: go build, go test,
the lane runs, `game lane QUEUE -- COMMAND`, hooks, and each mutants
worker. go's `-p` and go test's `-parallel` default to `GOMAXPROCS`, so
the limit bounds them too; game adds no `-p` flag.

the limit is per process, not for the machine. mutants with `--workers W`
runs W workers at once, so it can use up to W times N processors in all.
a `set` or `var` line for `GOMAXPROCS` does not undo it: game applies the
limit after them, and gives a hook the held value last.

a caller's `GOMAXPROCS` above N is lowered to N, and game says so once:

    gomaxprocs: GOMAXPROCS was 8; your game config holds it to 2

a value at or below N is kept. one that is no whole number of at least 1
is replaced by N, and said the same way. `game lanes` ends with the limit
in force, as `gomaxprocs: 2, from your game config`. without the line
game behaves as it did before.

the `game` line works in both files: `game 0.5.0` in your config says the
least game it needs, as it does in a `.game`. `gomaxprocs` is the reason,
since only game 0.5 and later knows it. when both files ask, the `.game`'s
stands and the refusal names it. an older game that meets a file
asking for a newer one says so, and does not stop at the first key it does
not know.

## 3. tell game what the repository is: .game

the second file lives in the repository and is committed. one setting
per line; game trees says which block it matched, or that none did.

    name game
    game 0.5.0
    gpu ./gpu/...
    lint width 80
    lint tab 2
    lint rows 25
    lint paragraph 4
    lint comments
    lint print
    lint exclaim
    lint shout
    lint words hyperscaler enterprise-grade blazing-fast load-bearing
    exclude spec-docs
    lint skip third_party/gogpu
    needs CONTACT who to reach
    wants SLAYER_SHELF where the shelf is, when not shelf/ in the tree
    rapid checks 1000
    target pre-build . :: sources verify
    cover 90
    cover allow internal/term/raw.go needs a real terminal, tested by hand

`name` selects the project block. `game` is the minimum version, and `gpu`
names packages whose tests drive the GPU. `lint skip` leaves vendored code
out of lint but does not omit it from a release. `needs` requires a value;
`wants` is optional. `pre-build` runs before builds and checks. `cover`
sets a package floor; each `cover allow` needs an explanation. `lint tab`
sets tab width, which is eight if omitted. `lint paragraph 4` sets a
four-sentence limit; `lint print` rejects bare prints outside package main.

Game 0.5 also reads [`.game5/`](game5-directory.md) after `.game`, with
`.game5/` taking precedence where both set a value. [`game convert`](game5-convert.md)
can prepare that layout; it leaves the original `.game` in place.

a `stack NAME REF` line names a member of a stack and the tag or branch
to take, and nothing about where it is fetched from. that place is in the
config of whoever runs game: the `dist` line of the `project NAME` block,
or, with `--from road`, its `road` line. `game trees` lists each member
with where it resolves for dist and for road, or why it does not.

an `include NAME REF` line names another stack where you would list its
members. game reads that stack's settings, its `.game` and its `.game5`,
at REF from its remote, which is found as a member's is, and takes its
members as this stack's: after this stack's own, in the order the includes
are said, and following that stack's own includes down. `build stack`,
`release stack` and `patch` do this. members are laid flat under their
names, so a member two stacks name alike is built once. one named at two
refs, or theirs in one stack and not in the other, is refused, and the
refusal says where each is named. an include that leads back to a stack it
came through is refused, and so is one that carries patches, which no
include lays. a name is in the stack once, as a member or as an include.
the dotfile does not say `include`, and an include is not marked theirs.

the `game` line is the least version of game the project needs, as
go.mod's `go` line is for go. it is `MAJOR.MINOR.PATCH`, with or without
a leading v. it may be said in your own config as well; the `.game`'s
stands when both say it.

a game older than the line refuses every verb that reads `.game`, and
says what the line asks for, what this game is, and `go install
github.com/janearc/game/cmd/game@latest`. `--help`, `--age` and `--who`
still answer.

a game knows its release when `go install` fetched it at one, or when
game built it at a commit a release tag is on. any other game, one
built from the road among them, runs and says nothing.

this is not go's `tool` directive. `go get -tool
github.com/janearc/game/cmd/game@v0.4.6`, run as `go tool game ...`, pins
one exact version that go builds, and go's build carries no game stamp.
the `game` line asks for at least a version of the game on your PATH. use
the tool line to pin, and the `game` line to refuse an old game.

## 4. the daily verbs

    game check       gofmt -l -w ., go vet, go test ./...; gofmt can
                     change files. the exit code is
                     the tests' own, never a pipe's. the tests run
                     once; with a `cover` floor, each Go package is
                     held to it from that run and one under it fails,
                     with its first uncovered lines. --cover also
                     says the coverage file by file; --html also
                     writes the html report and prints where
    game build       every cmd/* into bin/, stamped with the commit and
                     the commit's time; the same sources build the same
                     bytes
    game lint        the rules your config describes, counted; --look
                     lists every finding; a release wants zero
    game push        this branch to the road, the dirty remote
    game pull        fast-forward this branch from the road
    game merge NAME  merge a local branch into this one

pull and merge require a clean working tree and an attached branch. pull
refuses a divergent road; merge makes a merge commit when needed. if a
merge conflicts, it leaves the conflicts in the tree to resolve or abort.

a local road, a path, takes every commit, agents' included. a remote
road, a url, takes only main and the rc branches, as rc-v0.1.13:
`game push`, `game stick` and `game unstick` refuse any other branch
there before they commit or push.

the dist, the remote people see, only ever gets one flat commit per
release. the rest of this page is about getting from one to the other.

`game run --measure DIR NAME -- ARGS...` can also keep timing evidence
for a long run. [measuring a run](run-measurement.md) says what it records
and what the numbers cannot tell you.

## 5. pairing

    game stick       claim the repository
    game sticky      follow the claim
    game unstick     let go: remove the file, commit, push

if you set `game stick`, you write a file to that repository indicating it is
stuck. another person can then say `game sticky` and they will follow that
stick when building. 

a stuck repository cannot release, because it is assumed that you are still
working on it.

## 6. mutants, before you need them

    game mutants --bench

runs every suite unchanged and says how long the whole run would take at
your worker count. you can then increase the number of workers to whatever you
like (but if you are an agent, tread carefully, this is an unfriendly thing to
do).

    game mutants --workers 12

changes the source one small thing at a time and runs the tests against
each change. with no flag it sizes its workers from the machine, so
`--workers` is only for when you want another number.

each outcome is filed in `.game5/testing/results` as it finishes, and
the run's last line says where. run `game mutants` again after a stop and
it reuses what is filed. `.mutants` is the other file: it is where you
say which changes make no difference.

## 7. a release

    game release v0.4.1          every check, lint at zero, the sweep
                                 clean, then one flat commit kept for
                                 its push; refused while stuck
    game release diff v0.4.1     what that commit would publish, and
                                 each TODO or REMAINING file it left out
    game release push v0.4.1     the commit and its tag to dist
                            
                                 the push will not work without
                                 --publish when dist is not a path on
                                 this machine
    game release push v0.4.1 --sign
                                 the tag is signed with your own git
                                 signing key (user.signingkey; add
                                 gpg.format ssh for an ssh key)
    game release push v0.4.1 --pr
                                 the commit goes to the branch
                                 release/v0.4.1 on dist, with the tag,
                                 and gh opens a pull request into main.
                                 dist must be a GitHub url. merge it
                                 with a merge commit, not squash or
                                 rebase, so the tagged commit stays in
                                 main's history
    game release push v0.4.1 --dry-run
                                 the plan of that push, and none of it
                                 done. every check is made and said, and
                                 every write is said and not made

`--dry-run` takes the same flags as the push (`--pr`, `--sign`, `--publish`).
each line starts `check:` for what game looked at, or `would:` for what it
would do: the guard, the tag, the exact `git push --atomic`, the `gh`
command, each hook and the environment it would get. its one contact with
dist is a single read of dist's main, the tag and, with `--pr`, the release
branch; a tag or branch dist already has is a refusal, as it is in the push.
it goes past a refusal to say what else it can, says what it read and that it
wrote nothing, and its last line is `dry run: the push would go ahead` or
`dry run: the push would refuse at STEP`, with a nonzero exit. a form or flag
that `game release` refuses is refused under `--dry-run` as well. any other
verb's `--dry-run` only says what game would run.

what `release` does here is really quite simple: it takes the commits since
the last tag, and it flattens them into one commit so the commits with
assorted agent messages and weirdness do not go into the distribution. this
sounds kind of anathema to revision control, but the fact is, you still have
the road, and you probably have many roads. but nobody wants that stuff. they
want your dist. they want that clean release, one commit per tag. that's what
this does.

## after the first release

doc/maintainers.md, "game for maintainers", says what comes after: where
the source is and where the releases are, where a stack's members come
from, which game a project needs, how `.mutants` names its lines, what a
release does step by step and what to do when one stops halfway.
