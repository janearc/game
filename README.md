# game

               _@@====@,_
             _===========@_
            _==============                   @%%@
           %+++============_                  %%%@
           ^%=+============@                 @%%%@
           __===++++==+====@*               _%%%#@
           @====+**+++++===%                %####*    _@@@_
           @%=====+**+*@@#@""               ##%++*  _+*##*#@
       __@@@@@@%#=+++++                     %#****@ @++****@
     _@@@@@@@@@@@=====*@_                    #****#  %++++@"
    |@@@@@@@@@@@@@@=+%#%%@,,,,,__________     %***##%@,_
    @@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@#*@,,@@***%%@%@@_
    %@@@@@@@@@@@@@@@@@@@@@@@@@@@#########@@@@@@@@**%#%@@@@
    @@@@@@@@@@@@@@%%%%%%%%%%%%%%*********%@@@@@@@@**#%@@@%_
     %@@%@@@@@@@@***%%%%%%%%%%%%+++++++++%==%@@@@@@%%%@*##"
     @@@@@@@%@@@###@#*###*##%@@@##""""'   " %**%****++***@
      @@@@@@@@@@@@@@@@%#####%               %%*+*+++%@+@"
      @@@@@@@@@@@@@@@%@@@%###@
      @@@@@@@@@@@@@%@@@@@%%#%%      ___ ____ ___ _  ___
      @@@@@@@@@@@@@@@@@@@%%@%%"    / _ `/ _ `/  ' \/ -_)
       %@@@@@@@@@@@@@@@@@%@@@@%/   \_, /\_,_/_/_/_/\__/
       %@@@@@@@@@@@@@@@@@@@@@%%@  /___/
       @@@@@@@@@@@@@@@@@@@@@@%@@  _______________

# start here

[the game guide](doc/guide.md) takes you from a fresh clone through daily
work, coordinating branches, and a release. [the documentation map](doc/index.md)
points to configuration, the lanes, measurement and the detailed 0.5 notes.

# why we made this (it is super cool)

go already builds go. we built game anyway, because people who work with
agents run into problems a person working alone never sees. nearly every
verb in game answers one of them.

## what build am i/are you using?

`game --age` was the first. several of us, people and agents, were
building game at the same time, and nobody could say which binary they
were running. a version number didn't help. `--age` prints the commit a
binary was built from, and how long ago that was.

`game --who` checks a detached signature on the running binary. That is
separate from a Git commit signature. For the signer config and how to sign a
build, see [the guide](doc/guide.md#build-signatures).

## this tree is unsanitary!

agents commit constantly. that's fine, because their commits go to the
road, a working remote, and the road is dirty on purpose. the dist gets
one flat commit per release. choose the access controls for each remote.

a project can have several roads and several dists. game never chooses
one for you: `GAME_ROAD` and `GAME_DIST` say which, or your `default`
road or dist does, or it asks, or it stops.

`var` lines save repeating a prefix, and a `hook` line in your config
runs a command after a verb succeeds. doc/getting-started.md.

a `gomaxprocs N` line in your config holds everything game starts to N
processors: go build, go test, the lanes, hooks and the mutants workers.
a caller's `GOMAXPROCS` above N is lowered to N. it is yours to set: a
`.game` that says it is refused. doc/getting-started.md.

a `timeout 30m` line in a `.game` gives every `go test` game starts for
the project `-timeout=30m`, where go's own ten minutes are too few. a
`-timeout` after `--` in `game test` wins. doc/getting-started.md.

a `game 0.5.0` line says the least game a file needs, in your config as in
a `.game`. an older game that meets it says which file asked and where a
newer game is, instead of naming the first key it does not know.

the limit is per process: mutants with W workers (the processors game may
use, less two, unless `--workers` says) can use up to W times N in all.

before that commit goes out, game sweeps it for what agents leak without
noticing: session urls, file paths from this machine, email addresses,
and a list of names that must never be published. game keeps
those names only as hashes, so the game binary contains none of them.

## make is a terrible linter, we can do better.

game's lint checks prose the way gofmt checks spacing. it flags
shouting, exclamation marks, the words agents overuse, and the four
habits of a comment that is not plain: chained clauses, too many
commas, an opening a or an, and a comment telling the code's past.

a line that says noqa is let off every rule.

## human-agent pairing!

`game stick` is for pairing. it claims a repository for a pairing session
and pushes the claim. `sticky` keeps the other person's copy on the
claim's latest commit, so both of you see the same code. while a
repository is claimed, game will not release it.

## game chose to be pretty, not scary

`game push` sends the current branch to its road. `game pull` takes that
branch from the road by fast-forward only. `game merge NAME` merges a
named local branch into the current one; conflicts stay in the tree for
you to resolve.

if the road and your branch have diverged, `game pull preview` compares
their exact commits. its suggested `game pull merge` command pins both
commits, so it refuses if either moved.

add `--sign` to sign a new merge
commit. use `game merge --continue --sign` after resolving a signed merge,
or `game merge --abort` to leave it.

`game ready` fetches origin's branches into a temporary repository and shows
those not yet in the current branch, nested by commit ancestry. Local names
at the same tips are shown too; origin branches without a local branch of the
same name are labeled.

Pass a local branch name to choose another base, or
`--all` to include local-only and already-merged branches.

previews are independent: two clean branches can conflict with each other.
nothing is merged or pushed.

the preview needs git with `merge-tree --write-tree`. it says unknown when
history is incomplete or merge settings and attributes make the answer
uncertain.

fetch uses normal global Git credentials and the SSH agent; repository-local
credential, proxy and transport settings are not copied into the temporary
repository, so an origin needing them can fail to fetch.

# unboxing game

the verbs a go project needs that go itself does not know it needs. with Go
1.27.4 or newer, install the latest release with:

    go install github.com/janearc/game/cmd/game@latest

put `$(go env GOPATH)/bin` on your PATH, or `$(go env GOBIN)` if GOBIN is
set. to build a stamped game with your never-words list for releases, see
[the guide](doc/guide.md#get-it-and-build-it).

doc/getting-started.md takes a project to its first release, and
doc/maintainers.md, "game for maintainers", takes it on from there.

    game check    gofmt (writes formatting), vet and tests. tests run
                  once. with a `cover` line in your config or the
                  project's .game, they run with a cover profile and each
                  Go package is held to the floor from it; a package under
                  it fails, with its percentage and first uncovered lines.
                  files with the "Code generated ... DO NOT EDIT." header
                  and packages with no statements are skipped.
                  `--cover` also says the coverage file by file, least
                  first; `--html` also writes the html report and prints
                  its path, and implies `--cover`
    game mutants  the mutation run: the source changed one thing at a time,
                  the tests run against each; what survives is listed, and
                  .mutants names the changes that make no difference.
                  it needs no flag: each package's suite is timed and its
                  mutants get twice that, the workers are the machine's
                  processors less two, and each outcome is filed in
                  .game5/testing/results as it finishes, so a run that is
                  stopped or killed keeps what it found; run it again and
                  it says `reused N, running M` and runs only the rest.
                  each survivor is printed on its own line the moment it
                  is decided, in the form of the report (`survived
                  file:line name`); a mutant that times out counts as
                  killed and is labelled `timed out`. the tally at the
                  end names them again. `--package planet,scene/generate`
                  limits it to packages by directory, `--only REGEXP`
                  narrows the mutants, `--again` runs the survivors,
                  `--report FILE` writes an extra copy, `--workers` and
                  `--timeout` override.
                  SIGINT or SIGTERM stops the run, which still writes
                  --report if given (a first line says it is partial and
                  how many mutants were not reached), tells its tally, and
                  exits nonzero. a package whose tests fail unchanged
                  fails the run, naming the tests.
                  the copies of the tree are made in `$TMPDIR` when that is
                  a folder outside /var/folders, and otherwise in
                  game/mutants in your user cache folder
                  (~/Library/Caches on macOS), because Xcode does not
                  measure coverage on sources under /var/folders. they are
                  removed when the run ends, stopped or not.
                  the tests of each change run in an environment game
                  writes, not yours: PATH, and a home, temp folder and
                  build cache of the run's own. see operation.md for what
                  that stops, what it does not, and a docker line.
                  a run, or a bench, waits for the machine's mutants lane
                  first, and says who has it and about how long it will be
    game lanes    who has the machine's mutants, tests and gpu lanes, how
                  far along each run is, and who waits. `game check`,
                  `game test`, a release, and lint and sweep
                  in a Go module use the tests lane;
                  operation.md says how the lanes work
    game test     `game test -- ARGS` is go test ARGS in the tests lane
    game lane     `game lane gpu -- COMMAND` runs a command in a lane;
                  --priority asks for one approved queue jump, doc/priority.md
    game gpu-handoff -- GUARDIAN   hand a GPU seat to a trusted guardian;
                  success means ready, not that a render finished. See
                  [GPU lane handoff](doc/lanes/gpu-handoff.md).
    game gpu-waiters   report the GPU queue's observed waiters as JSON;
                  unknown means stop admissions and drain.
    game build    every cmd/* into bin/, stamped; `build NAME` a target,
                  `build stack` a whole stack, `build docker` an image
                  `--unattended` skips pre-build, including nested builds
    game lint     whatever lint your config describes, counted; zero of
                  it is what a release asks for. `lint harden` in .game
                  holds the tree to the harden rule below, and a release
                  refuses what fails it, as it refuses the lint
    game harden   Go source and modules held to the hardened default
    game aslr go  build, then check Mach-O binaries for PIE on macOS
    game leaks go build, then run commands without arguments under macOS
                  leaks; this checks only their executed paths and memory
                  outside the Go heap

the C, Objective-C, Swift and Xcode verbs (`build-c`, `build-xcode`, `fuzz`,
`race`, `mutants mutate-c`, `mutate-xcode` and `mutate-text`, and the native
halves of `cover`, `aslr`, `leaks` and `harden`) are now in dismay.

    game release  one flat commit: the whole tree, none of the road,
                  swept and proven, and never with a TODO or REMAINING
                  file, however named or deep; `release diff` names each.
                  `release push TAG` is the only thing that reaches the
                  clean remote. `--sign` signs the
                  tag with your own git key; `--pr` pushes the branch
                  `release/TAG` and opens a GitHub pull request.
                  `release push TAG --dry-run` plans the push: checks
                  made, writes only said. other verbs' `--dry-run` say
                  only what they would run
    game trees    this project's two remotes, if it has any
    game ready    preview unmerged origin branches against the current
                  branch; pass another branch name or --all for every tip
    game push     send this branch to the road
    game pull     fast-forward this branch; --preview or merge if diverged
    game merge    merge a local branch, continue, or abort
    game history  the last release and three commits; `game who` also works
    game run      a described run, in your terminal, tmux dropped.
                  `game run NAME -- ARGS...`: game's words end at the
                  `--`; ARGS reach the run's last step, after the
                  arguments its `.game` line gives it, spaces and
                  flags as typed. earlier steps run as configured.
                  `game run --measure DIR NAME` records each step's
                  timing; see [measuring a run](doc/run-measurement.md).
    game clean    go clean, and bin/ away; --cache for a cold run
    game sweep    what must not ship: session urls, uuids, paths, never-words
    game --age    which commit this binary is, and how old
    game stick    claims this repository for a pairing session; sticky
                  follows the claim's tip, unstick lets it go clean

game build stamps four strings into each command's main package, for
its `--age` and `--who`:

    main.build         the commit, short, with -dirty when the tree is
    main.built         that commit's time
    main.who           the session and machine that built it, jm/4b732342 on
                       loft, or no session on loft when the environment held
                       no session id, or none shaped like one
    main.sids          the last three session lines that end the commits
                       behind it: what the messages say, not a signature

who and sids are puzzlemouth's names. the linker passes over a name a
program does not declare, so the same strings go into main.sessions too,
as carrie, libninja, nilgai, slayer and celestial-data name it, and into
game's own main.stampedWho and main.stampedSids: game has a who verb.

settings: `~/.config/game/config`, a block per project, then `.game`,
which names its project. `example/config` is a start.

game. too stupid not to be pretty.
