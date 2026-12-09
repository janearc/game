# oh, agents, how we love them

agents do lots of work for us, but sometimes they're a little too enthusiastic.
so we have two trees, which we will call `-dist` and `-road`.

`-road` is the tree you work in. `-dist` is the remote you push to, for
distribution.

you configure your remotes in your game config, which lives in
`~/.config/game/config`.

a project may have several roads and several dists, and `var NAME VALUE`
lines let a value say `$NAME`.

game never picks among several for you and never uses all of them:
`GAME_ROAD` or `GAME_DIST` names the one, by number from 1 or as written.
without it the block's `road default PATH` or `dist default PATH` is used,
then a terminal is asked, and otherwise game stops before it does anything.

a `hook VERB :: COMMAND` line in your config runs
a command after that verb has succeeded; `release` means a release pushed.
doc/getting-started.md has the details.

when you want to cut a release and you want it to be
clean and free of your environment variables or all caps and so on, which
agents do because they want to be helpful, we just clean that up. this was a
primary consideration in the operation of `game`.

```
$ game trees
road: ~/git/roots/game-road.git
dist: github.com/janearc/game

$ game build [optional: target]
# ... game builds this locally for you, from road

$ game release v0.3.0
# ... game cuts a release at tag v0.3.0 with extensive linting
# ... when this completes successfully you may push

$ game release push v0.3.0
# ... game pushes a flat build from your tree in road to the dist remote

$ game release push v0.3.0 --sign
# ... the same, and the tag is signed with your own git signing key:
# ... user.signingkey must be set, and gpg.format ssh for an ssh key

$ game release push v0.3.0 --pr
# ... the commit goes to the branch release/v0.3.0 on dist, with the tag,
# ... and gh opens a pull request into main. dist must be a GitHub url.
# ... merge it with a merge commit, not squash or rebase

$ game release push v0.3.0 --pr --dry-run
# ... the plan of that push: every check made, every write only said,
# ... and gh never run. other verbs' --dry-run only say what they run
```

## the never-words

the names that must never reach a dist live in one list outside every
repository, `~/.config/game/sweep.words`: a word or a name of two or three
on each line. `game build`, building game itself, bakes the list into
`internal/sweep/never/hashes` as salted hashes before it compiles.

go embeds that file when it builds game, and git ignores it, so neither a word
nor its hash reaches a commit. the salt is made once and kept beside the list,
in `sweep.salt`, so the same list builds the same binary. game refuses an
empty or symlinked salt instead of replacing it.

the binary contains the salt and hashes, so someone with it can check
guesses against the list. the hashes do not keep predictable words secret.

move an empty salt aside before rebuilding. if an existing salt has multiple
hard links and needs its permissions tightened, give it a private copy first.

the sweep hashes every word it reads, and every run of two and three, so
a name broken across a line is still caught. a hit says "a never-word" and
not which one. change the list, then build game again.

a game built without the list does everything but release: `game sweep`
will not call a tree clean, and `game release` refuses and says why.

## what a build is stamped with

`game build` also stamps the release tag the commit is at, such as
v0.4.6, which is the version a `game` line in `.game` is compared with.
a commit at no release tag stamps none: releases are tagged on the dist,
so a tag behind a road's commit is older than what is built.

a game made by `go install` at a release has its version from go
instead. a game with no version runs under any `game` line and says
nothing: a road build has no release by design.

`game build` stamps each binary with four things. They are the short
commit it was built from, marked `-dirty` when the tree had changes, and
the time of that commit, not the clock. They are who built it, and the
sessions named in the commits.

`game --age` reads back the commit and its time. a tool built this way
can read the builder and the sessions with `--who`. go's `-trimpath` keeps
the builder's paths out of the binary.

the never-words are not in that list. go embeds
`internal/sweep/never/hashes` as the file stands when it compiles. git
ignores that file, so the commit does not say which list a binary carries.

only `game build` of game itself writes the file, in its own process, before
it compiles; no other project's build touches it. `go build` builds game once
from the file as it stands, then `bin/game build` builds it again and bakes.

if the list is missing but hashes exist, the build stops and leaves the hashes
alone.

nothing compares the embedded hashes to the list on disk. so two
binaries from one commit can differ in what they refuse. after the list
changes, build game again. a game whose hashes are out of date does not
say so, and none says how old the list is.

## what a mutants run can reach

a mutant is broken code, and its tests run with your permissions. so
`game mutants` does not hand them your shell. every `go list` and `go test`
it runs gets an environment game writes. the run makes a folder for it,
and removes the folder when the run ends, stopped or not.

what the workers are given:

- `PATH`: yours, so go, git and nice are found
- `HOME`: a folder of the run's own, holding one `.gitconfig` with the
  name "game mutants", an address at example.invalid, and `main` as the
  branch a new repository starts on
- `TMPDIR`: a folder of the run's own for each go test
- `GOCACHE`: a folder of the run's own, shared by the workers
- `GOMODCACHE` and `GOPATH`: yours, as `go env` gives them
- `GOPROXY`, `GOSUMDB`, `GOPRIVATE`, `GONOSUMDB`, `GONOPROXY` and
  `GOINSECURE`: yours, as `go env` gives them, `go env -w` settings
  included, so a module fetches as it does for you. one with no value is
  left out
- `GOTOOLCHAIN`: yours, as `go env` gives it, so a go.mod that asks for a
  newer go than the one on your PATH gets it, as it does for you
- game asks your go for these in the folder it runs in. in a module that
  names a newer toolchain, the asking can switch go to it, and fetch it
  if your module cache lacks it, as any go command there would
- `GOFLAGS`: empty. go then builds a module with a vendor folder from it,
  and any other without changing go.mod. your own flags are not carried
- `GOWORK=off`, `GIT_CONFIG_NOSYSTEM=1`

nothing else passes. there is no `SSH_AUTH_SOCK`, none of your `GIT_*`
variables, and nothing else from the shell game was started from; the
one `GIT_*` the workers have is game's own.

the identity is in the `.gitconfig` and not in `GIT_AUTHOR_*`, because
those win over a repository's own configuration and would change what a
test sees.

the machine's own git settings are hidden from the workers: on a mac they
carry a keychain for your credentials. they also say a new repository
starts on `main`, which is why the `.gitconfig` says so instead.

a test that makes a repository with no `HOME` gets no `.gitconfig`, and
starts on git's own default, `master`: such a test says `git init -b
main` itself.

so a mutant's tests can build differently from your own `game check`:

- `CGO_ENABLED`, `CC` and the other `CGO_*`, `GOEXPERIMENT`, `GOOS`,
  `GOARCH` and the like are not carried. a project that needs one fails
  its unchanged suite, and the run says so before any mutant runs.
- `go env -w` settings other than the fetch ones and the toolchain are
  not seen: the workers' home has no go env file.

the run's first lines say the environment is cleared, and where the home,
the temporary folders and the cache are.

the cache starts empty, so the run builds the standard library once.
game builds what a suite needs before it times the suite, so that
build is not counted against `--timeout`. a run that fills your own build
cache with tens of gigabytes no longer does.

### what this does not stop

a mutant of code that names a path outright can still write to it. a
mutant can still read anything you can, and with a network it could send
it somewhere.

game does not use an OS sandbox. `sandbox-exec` is deprecated on macOS,
and a release gate must not depend on something that can be withdrawn.

the rule for a project's own tests: they must not run code that writes
outside a temporary directory, and code must not fall back to real data
under the home directory when nothing names a path.

### running inside a container

for code that names a path outright, or for a run that must not reach the
network, run game in a container. the source and the module cache are
read only, the scratch space is a memory filesystem, and there is no
network.

the run makes its own build cache in its folder in `/tmp`, so there is no
cache to mount:

    docker run --rm --network none \
      -v "$PWD":/src:ro -v "$(go env GOMODCACHE)":/modcache:ro \
      --tmpfs /tmp -e GOMODCACHE=/modcache -e TMPDIR=/tmp \
      -w /src golang:1.27 game mutants --report /tmp/mutants.report

game is not changed by this. the image needs game in it, and the tests
then run on Linux, not on the platform of the host. a result that depends
on the host's platform differs.

## the lanes

a mutation run and a test suite each load the whole machine. every `go
test` builds with as many compilers as there are cores, and a mutation run
does that again for every mutant. two at once is how a laptop runs out of
memory, so game takes turns.

game has five queues of its own. each keeps one lane open, and opens
more only when the machine has room, as the section after this says:
up to three for mutants, tests and render, and never more than one for
training and gpu.

- `game mutants`, and `game mutants --bench`, wait for the mutants lane.
- `game check`, `game test`, the check inside `game release` and `game
  verify`, and `game lint` and `game sweep` in a Go module, wait for
  the tests lane. a module game does not manage, with no `.game` and no
  block in your config, waits all the same.
- the render lane is for CPU render work, through `game lane render`.
- the training lane holds one training job at a time.
- the gpu lane is for what drives the GPU. it never opens a second lane:
  one job saturates the GPU, so the machine's room says nothing of it.

a `lane` line in your game config adds a queue of your own, or changes
the most lanes one of game's opens:

    lane operator 2
    lane render 1

a name is lowercase letters, digits and hyphens, 32 at most, and does
not start with a hyphen; the number, if the line has one, is 1, 2 or 3.
anything else is refused by line, and so is a name said twice.

a queue opens three lanes at most, so `lane operator 4` is refused by
line, and the refusal says three is the most.

the number is the most the queue opens; it keeps one lane open, and a
`least` file in its folder keeps more. a `most` file can still lower it.

a line that names one of game's five gives it that most: `lane gpu 2`
lets the gpu queue open a second lane. one with no number leaves it as
it was. a new queue with no number has three at most, as mutants has.

the lines also set the order lanes are taken in: your own queues first,
in the order your lines say them, then mutants, tests, render, training,
gpu. a line naming one of game's five does not move it.

the lines are yours: a `.game` that says one is refused, since every
game on the machine shares the lanes. with no lines the queues are the
five, as they always were.

two games with different configs share a queue's folder, but each holds
it to its own config's most and order, so say your lanes the same, in
the same order, in every config that takes them.

a `.game` names the packages that drive the GPU, a pattern a line:
`gpu ./gpu/...`. a check or a `game test` whose packages, or
what they and their tests import, take in one of them waits for the gpu
lane after the tests lane, and holds both to its end.

For a package-only invocation such as `game test -- ./plain` or
`game test -- all`, Go resolves the package patterns and their imports.
When the project declares GPU packages, forwarding Go options or named
source files takes the GPU lane conservatively.

For example,
`game test -- ./plain -run TestOne` can wait for GPU capacity even if
the selected test only uses the CPU.

go list says what a run's packages import. a run it cannot answer for
takes the gpu lane, and says why: a wrong guess costs a wait. a project
with no `gpu` line takes no gpu lane, and go list is not asked.
`game mutants` does not take the gpu lane.

the queues run beside each other, not one after the other: a mutation
run and a test suite can load the machine at the same time. each queue
only keeps runs of its own kind from piling up.

`game test -- ARGS` is `go test ARGS` in the tests lane, in the folder
it is run in: `game test -- ./psf -run TestAFit -count=1`. its output and
its exit code are go test's. the `--` is needed before any flag, since
game reads a word that starts with `-` as one of its own.

`game lane QUEUE -- COMMAND ARGS` runs any command in a lane of that
queue, held until it ends: `game lane gpu -- ./bin/firang draws`. while
it waits it is told who has the lane, as a waiting check is. its output
and its exit code are the command's.

the queue is one of game's five or one a `lane` line names; any other
is refused, with the list.

`game lanes` names such a run by its command and folder, and its next
run is told how long the last one took.

a run that holds a lane marks it in `GAME_LANES` for everything it
starts, as `KIND=LANE`. a game started under it that needs a lane of the
same kind runs in that one and does not queue behind its own parent.
`game lane tests -- make` whose make runs `game check` does not wait.

the mark is trusted while the lane's lock is held, by whoever holds it.
a mark left in an old shell is passed over while its lane is free; if
another run holds that lane by then, a game started there runs beside
it. start games from a shell a lane did not start.

lanes are taken in one order, the order `game lanes` shows them, so no
two runs each hold one and wait for the other: your own queues, in the
order your lines say them, then mutants, tests, render, training, gpu.
a game inside a lane refuses to take a lane that comes before it.

a queue of your own comes first because it is the outer one: what runs
in it may take game's lanes, and they come after it.

a game inside a lane knows only the lanes its own config names. one
started with another `GAME_HOME`, or another config, does not see your
queues: it will not refuse to take one of them out of order, and cannot
take one it does not know. keep a lane's command under the same config.

`game lane gpu -- game check` is refused, as the check would take the
tests lane after the gpu lane. run the gpu work inside the test run
instead, or use `game test`, which takes both in order.

a run that has to wait says so on stderr: who has the lane, how far along
it is, and about when the waiting run starts. it is told again when a run
ahead of it ends, every five minutes between, and once more when its lane
opens. nothing polls for a lane: the system wakes it.

`game lanes` shows every queue, from any folder: those your config knows,
then any queue whose folder is in the cache and which your config does
not name, said first as `operator: known only from the cache, not your
game config`.

its runs show all the same, held to the queue's own most, which may not
be the most another config holds it to. such a queue is only read: what
a dead run left in it is left there.

when your config has a `gomaxprocs N` line, `game lanes` ends with
`gomaxprocs: N, from your game config`.

lanes bound how many runs share the machine. `gomaxprocs` bounds how many
processors each run's go and test binaries use, so a loaded machine can
be held down by both. game holds `GOMAXPROCS` to N for what it starts.

a mutants run says so in its first words, and gives each worker the
same value. the limit is per process: with `--workers W` the run can
use up to W times N processors in all.

the queues are folders in `game/lanes` in the user cache folder
(`~/Library/Caches` on macOS), and every game the user runs shares them.
there is no daemon to start.

a lane is a lock file there, `lane-1` and on, and a run in a lane holds
its lock. the system, not anything written in a file, decides that no two
runs share one. each run also holds a lock on its own ticket, which says
who it is and how far along.

when a run ends, however it ends, the system lets go of its locks. that is
true of kill -9 too: the lane goes to the next run at once, and the next
run that looks clears the dead ticket. nothing needs cleaning by hand.

## another lane, when the machine has room

the run at the head of the line, with every lane open taken, measures the
machine before it waits. it looks twelve times, five seconds apart: the
load average over the last minute must stay under the number of cores,
and at least half the memory must stay free.

before it measures, it tries the lanes once more a tenth of a second
later: a run that gave up its wait on the first lane holds it for an
instant when it comes free, and the second try takes it.

when every look finds room, the run opens another lane and starts, and is
told why, with the most load and the least free memory it saw. one look
without room is enough to say no, and the run is told that too, with the
numbers. it measures again when it is next told where it stands.

a queue opens at most three lanes. a run waiting behind another never
measures. a run at the head waits on the first lane, so it is woken when
that run ends; a lane after the first few the queue keeps open is found
only by measuring.

a lane that comes free while a run measures is never left idle. the run
takes it at the next look, within five seconds, and gives up the measure.
a measure is for another lane, not a reason to leave one empty.

a file named `most` in a queue's folder lowers its most: `1` keeps the
queue to one lane, `2` to two. it never raises it: a number above three
is three, and anything that is not a count is passed over.

a file named `least` in a queue's folder keeps that many lanes open
without measuring: `2` means the run at the head takes either of the first
two lanes the moment one is free, and `3` any of three. it looks at the
other lanes about once a second while it waits.

measuring still decides the lanes above `least`, and `most` caps all of
it: a `least` above `most` is `most`. a missing file is one lane. a file
that cannot be read, or says anything but 1, 2 or 3, is passed over, and
the run says so on stderr, once.

`game lanes` shows it, as `tests: 2 lanes, 0 running, 4 waiting, at least
2, at most 3`.

a mutation run names its own folder in its ticket: the copies of the
tree, its home and its build cache. when it dies without leaving, the run
that clears its ticket removes that folder too, and says so on stderr and
in `game lanes`.

it removes only a real folder, not a link, whose path is absolute and
written clean, whose name begins `game-mutants-`, and which holds the mark
the run left in it naming its ticket. a ticket naming anything else is
said and left.

folders left by a game older than the lanes have no ticket, and are not
touched: remove those by hand.

a run that finishes leaves how long it took in `took/`. the next run of the
same tree is expected to take as long, and runs waiting behind it are told
so.

if the run in a lane is stuck:

- `game lanes` names it and its pid.
- stop that process. the next run starts at once.
- removing its ticket does nothing for the lane: the lock is the lane.
- a mutation run killed outright can leave its `go test` processes
  behind. they keep loading the machine until they end; their folder is
  cleared from under them.

a game older than this one takes no lane. the lanes hold only when every
agent and shell on the machine runs this game or newer.
