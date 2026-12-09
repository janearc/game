# changelog

## v0.5.7 9 dec

- a repository of several Go modules, each with its own go.mod, is
  checked whole: vet, staticcheck, gosec, govulncheck, the tests, cover
  and the gpu lane run in every module, not the root's alone.
- a tree with a go.work and no go.mod at its root is a stack, and
  `game check` passes over it, as it always has.
- a failure below the root names its module. a directory git ignores is
  no module. `game test` runs one go test from where it is started; to
  choose its lanes, it asks each module of the packages it holds.
- the release carries its fingerprint, at
  `.game5/metrics/fingerprint-TAG.txt` in the release commit, and writes
  nothing in the working tree, which is as clean after as before.
- `game release` and `game verify` refuse, naming why, when the modules
  cannot be read, rather than passing over the build of the binaries.
- a nested module's cover profile names its directory so no two share
  one, a dash or underscore in it too: a/b and a-b are both run.
- `status`, `check --stale`, `fingerprint`, `reach` and `mutants` cover
  every module, and say which module they cannot key.
- a remote road, a url such as a GitHub repository, takes only main and
  rc branches, as rc-v0.1.13. `game push`, `game stick` and `game
  unstick` refuse any other branch there, before they commit or push.
- git's own account of where a push goes decides, so a remote's name and
  url rewrites count. a local road, a path, takes every branch as before.

## v0.5.6 6 dec

- fix: fingerprint blocks release

## v0.5.5 6 dec

- Use Puzzlemouth v0.1.5 for legacy flag spellings, the bare `who` alias,
  and optional `mutants --again` values. Required option values and words
  after the option delimiter retain their original spelling.

- `game mutants --engine gomutants` selects the pinned external engine.
  Each invocation runs one engine. Game remains the default during
  the [comparison](doc/game5-mutants.md#engines).

- feat: process sampler
- feat: ml/training queue ("lane")
- feat: balanced gpu lane sharing
- feat: `lane NAME [MOST]` in your game config adds a lane, or changes
  the most of one of game's own; `game lanes` also shows a lane folder
  in the cache that your config does not name
- feat: `game lint --since REV` and `game sweep --since REV` check only the
  files added or modified since REV; lint runs staticcheck only on their
  packages

## v0.5.4 27 nov

- fix: sweep incorrectly flagged http
- fix: sweep incorrectly flagged `/home/`
- fix: mutants runs discarded by default

## v0.5.3 26 nov

- moderate doc patch

### added

- `game build --unattended` skips the pre-build and says so, for a machine
  that cannot meet it, such as a hosted runner without the project's
  sources. it sets `GAME_UNATTENDED`, so a `game build` run by a target's
  step skips it too.

### fixed

- use a published `libtheme-css` release so `go install` can resolve it.

## v0.5.2 25 nov

- docs: minor update to `doc/maintainers.md`

## v0.5.1 24 nov

### fixed

- BUG: `game install` in another project installed game, not the project: run
  in barkeep, it wrote over `~/.local/bin/game`. it now installs the project's
  built commands, `bin/NAME` for each `cmd/NAME`, and names any not yet built.
  in game's own tree, or outside a module, it installs game.

## v0.5.0 22 nov

### issues

- answered in this release, each cited at its line below: issues 1, 2,
  4, 6 to 14 and 16.
- issue 5, game for maintainers: `doc/maintainers.md` is in the tree.
- open, and not answered here: issue 3 (a stack line does not say where
  its member comes from), issue 15 (quiet), and issue 17 (sweep reads
  mp4, png and jpg for never-words and addresses as if they were text).

### fixed

- bug where nested game files were sometimes ignored

### added

- a `timeout DURATION` line gives every `go test` game starts for the
  project `-timeout=DURATION`. without it go's ten minutes stand.

### breaking, on purpose

- `game bounce` is gone. the `author` key stays: it is your
  name. sweep and release refuse it in what ships, stick claims a
  repository with it and needs it, and hooks get it as `$author`.
- building game needs go 1.27.4 or later: the go line in go.mod is
  1.27.4.
- the dotfile may have `var` lines and several `road` and `dist` lines in
  a block, so an older game refuses a dotfile that uses them.
- a `$` in a value starts a var; any other `$` is refused by line. write
  `$$` for a dollar.
- a `GAME_ROAD` or `GAME_DIST` that matches none of a project's remotes is
  refused, even when the project has one.
- under `--dry-run`, a release form, tag or flag the real command would
  refuse is refused, nonzero: `game release --dry-run` with no tag is an
  error now, not "would run".
- a stack member whose block has several roads or dists is refused.
- `game cover` is gone: `game check` runs the tests once, with coverage,
  and `--cover` and `--html` give cover's reports.
- a release, and a release stack, refuse an `omit`, `exclude` or `sweep
  allow` line in a `.game` below the top that the top's does not cover.
  a release never read such a line: a folder that said `omit reports`
  shipped them. doc/maintainers.md, "a .game below the top". (issue 16)
- a stack line or an include line that names a name the stack has
  already is refused: members are laid flat under their names, so a name
  is in the stack once.
- `check --measured`, `verify` and `release` refuse a checkout whose
  `bin` or `bin/.cover` is a link that leaves the tree, before any test
  runs. an absolute link is refused too, even when it points back
  inside the tree: make it a relative link inside the tree, or a folder.

  a link at `bin/.cover/go.html` or one of the profile names is removed,
  not followed.
- a new mutants report, the tables `sizes` keeps in `bin/stack` and the
  stack's `go.work` are written 0600, not 0644. `bin/.cover`, `bin/stack`
  and `bin/include` are made 0750. `bin` itself stays 0755.
- a stack member whose old clone cannot be cleared fails with the
  removal error, where git's own refusal to clone into it came before.

### the rest

- `lint skip PATH` in a `.game`: lint reads nothing under PATH, a file
  or a directory, as it already reads nothing under testdata/. it is for
  vendored code. unlike `omit`, the path still ships in a release, and
  build and tests are unaffected. `game harden` still reads it.

- `wants NAME why` in a `.game`, beside `needs`: a setting the
  repository takes when your config sets it. runs and targets get it
  then; when it is not set nothing is passed and nothing is refused.

- an unknown verb that names a run in the `.game`, whole or as the
  first words of a hyphenated name, gets one more line after the
  refusal: "did you mean `game5 run sources-fetch`?", naming game as it
  was called. the exit status is unchanged.

- an `include NAME REF` line in `.game`, or in `.game5/includes/`, names
  another stack whose members are this stack's, read at REF from its
  remote. `build stack`, `release stack` and `patch` lay them, after
  this stack's own, in the order said, following its includes down.

  a member two stacks name alike is built once. a member named at two
  refs, or theirs in one stack and not in the other, is refused, and so
  is an include that leads back to a stack it came through, or that
  carries patches.

- `game build stack` says each member's size after its table: lines of
  go code, go tests, markdown and all text, the ratio of tests to code,
  the share of statements its tests ran, and o200k tokens, with a total.

  the table is kept in `bin/stack/sizes.txt` and each file's tokens in
  `bin/stack/tokens.txt`. the coverage comes from the tests `game verify`
  already runs, which now run with a cover profile. the tokens are
  counted with a vocabulary built into game, so no count uses the network.

  this adds `github.com/pkoukk/tiktoken-go` and its offline loader, and
  makes game's binary larger by the vocabularies they embed.

- `game build stack` places every member, cloned and patched, before it
  builds any, and writes `bin/stack/go.work` over them: the go.work
  `game release stack` writes, read from the clones. each member then
  builds against the others. `--here` writes none.

  before, a stack that commits a go.work naming its clones failed at its
  first member, since the others were not there yet. one at a time, the
  first failed member in the stack's order still stops the run, but the
  members after it have been placed.

- the go.work a release stack writes names a `toolchain` line when a
  member's go.mod asks for one: the newest of them, and none when no
  member asks. before, it wrote a `go` line only, and a build used the
  toolchain of whoever ran it.

  the go.work `game build stack` writes takes the same line, and the
  same modules: those a member's `omit` lines leave out are not in it,
  and a go.mod a patch adds is.

- `game mutants` finds a relative `replace` that leaves the tree, as a
  stack's members name each other (`replace x => ../puzzlemouth`), and
  copies that directory into each worker's folder beside the tree, so
  the copy builds where the tree builds.

  before, the copy lost the replace and the tests failed, or went to the
  proxy.

  a replace whose directory is not there now stops the run, and says
  which replace and which directory; before, the run went on if the
  tests did not need it.

  a replace that holds the whole tree, as `../` does, is refused rather
  than copied once for every worker, and so is one that reaches it
  through a link.

- there is no `cmd/never` and `game build` no longer makes `bin/never`.
  building game bakes the never-words in itself, with no `go run`, and
  `sh bootstrap.sh` has the game it builds bake them. the hashes are the
  same for the same list.

- `game check` runs the test suite once instead of twice. with a `cover`
  floor or a report asked for, the tests run with a cover profile and the
  floor and the reports read that run's; go's test cache applies to it.
  a release's checks and `game verify` still run the tests fresh.

- your game config can say `game 0.5.0`, as a `.game` can. an older game
  that meets a file asking for a newer one says so, and names the file,
  instead of naming the first key it does not know.

- the vim syntax in `contrib/vim` marks `$NAME`, `${NAME}` and `$$`, and
  shows in red a `$` that game refuses and a `default` with no path. it
  marks a version, as in `game 0.5.0`, and the name after `set`, `needs`,
  `stack`, `var` and `hook`, and `road default`, which it never did.

- a `gomaxprocs N` line in your config holds `GOMAXPROCS` to N for game
  and everything it starts: go, the lanes, hooks and the mutants workers.
  a caller's value above N is lowered to it and said once on stderr.

  it is the dotfile's only: a `.game` that says it is refused by line, as
  is a bad N or a second line. `game lanes` ends with the limit in force.
  without the line game behaves as before.

  the limit is per process: mutants with `--workers W` can use up to W
  times N in all. a `set` or `var` line for `GOMAXPROCS` does not undo it.

- `game release push TAG --dry-run` (with `--pr`, `--sign`, `--publish`)
  shows what the real push would do and does none of it: each check is
  made and said, each write is said, gh and the hooks are not run.

  the only contact with dist is one read of its main, the tag and, with
  `--pr`, the release branch.

  it goes past a refusal and ends `dry run: the push would go ahead`, or
  `would refuse at STEP` with a nonzero exit. other verbs' `--dry-run`
  still only say what they would run, except that a release form or flag
  that the real command refuses is refused under `--dry-run` too.

- `game release push` refuses, before it makes a tag, a tag (or with
  `--pr` a `release/TAG` branch) that dist already has, and says what to
  do. the plan makes the same check.

- this changes the dotfile's format. a project block may say several
  `road` lines and several `dist` lines, and `var NAME VALUE` lines make
  `$NAME` and `${NAME}` in the values of the same file (so do the author,
  name, license and words lines; `$$` is a dollar).

  an older game refuses a dotfile with a `var` line or a second `road`
  or `dist`. a value with a `$` is read as a var, and any other `$` is
  refused: write `$$` for a dollar. this breaks old values on purpose.
  a `.game` that uses vars should say `game 0.5.0`. (issue 13)

- with several roads or several dists game never chooses one and never
  sends to all: `GAME_ROAD` or `GAME_DIST` names the one, by number from 1
  or as written; on a terminal game asks; otherwise it lists them and
  stops before it does anything.

  a stack member with several is refused. `game trees` lists every road
  and dist, numbered, and says how to choose the dist its guard goes on.
  a `GAME_ROAD` or `GAME_DIST` that matches no remote is refused even
  for a project with one, so a remote that is not its own stops you.

- `road default PATH` and `dist default PATH` mark the one to use when
  no variable says, in your config only, one of each at most. the order
  is the variable, the default, a terminal, a refusal. a stack member
  with several is refused, default or not. `game trees` marks it.

  `default` with no path is refused; write `./default` for that path.

- `hook VERB :: COMMAND`, in the dotfile only, runs a command with `sh -c`
  in the repository after the verb has succeeded, with your vars, author,
  name and verb in its environment.

  `release` is a release pushed, and adds release and dist. a failing
  hook is said on stderr and the verb still succeeds. a `.game` that
  says a hook is refused. (issue 14)

- game's own tests reach no other machine. remotes and gh are behind
  interfaces with mockgen mocks, and every test git runs with
  `GIT_ALLOW_PROTOCOL=file`, `GIT_SSH_COMMAND=false` and no ssh agent.

- `game release push TAG --sign` makes a signed tag, with your own git
  signing settings, and refuses first if `user.signingkey` is not set.
  (issue 11)

  `--pr` pushes `release/TAG` and the tag to a GitHub dist and runs `gh
  pr create` into main; if gh fails, the error gives the command to run.
  (issue 12)

- every `--from` says its values and default: `dist (the default) or
  road`. `game trees` lists each stack member with its ref and where it
  resolves for dist and for road, or the refusal each would meet.

- a `.game` can say which game it needs at least: `game 0.5.0`. an older
  game refuses every verb that reads `.game`, naming the version asked
  for, its own, and `go install github.com/janearc/game/cmd/game@latest`;
  `--help`, `--age` and `--who` still answer. (issue 4)
- a game that cannot tell its version runs, and says nothing. a bad
  version, or a second `game` line, is refused by line. your own config
  may say the line too; the `.game`'s stands when both do.
- `game build` stamps the release tag the commit is at as the version,
  and none at a commit no release tag is on.

- `game run NAME -- ARGS...` passes ARGS to the program instead of
  dropping them: they follow the arguments the `.game` line gives the
  run's last step, as typed. earlier steps of a run are unchanged.
  (issue 2)
- `game test -- ARGS` is go test ARGS in the tests lane, in the folder it
  is run in; its output and exit code are go test's. (issue 7)
- `game lane QUEUE -- COMMAND` runs any command in a lane of the
  mutants, tests or gpu queue, held to its end. its output and exit code
  are its own; `game lanes` names it by its command. (issue 9)
- a gpu queue, of one lane, which never measures for another. (issue 6)
- `gpu ./gpu/...` in `.game` names the packages that drive the GPU. a
  check, a cover or a `game test` whose packages reach one, through what
  they or their tests import, holds the gpu lane after the tests lane.
- `game lint` and `game sweep` wait for the tests lane in a Go module,
  as check and cover do, managed by game or not. (issue 8)
- a run in a lane marks it in `GAME_LANES` for what it starts. a game
  started under the mark runs in its parent's lane and does not queue
  behind it, while the lane's lock says the parent still holds it.
  (issue 10)

- a `.game` whose only lint lines are `lint allow` keeps the lint rules
  of your game config, with its allowances beside them. an allowance
  counted as a rule, so it replaced them all, and `game lint` said it
  had no config.
- `mutants` runs every `go list` and `go test` in an environment game
  writes, not the caller's. (issue 1)
- the workers get PATH, a HOME with one `.gitconfig`, a `TMPDIR` and a
  `GOCACHE` of the run's own, and the caller's module paths, fetch
  settings and toolchain as `go env` gives them.
- nothing else passes: no `SSH_AUTH_SOCK`, none of the caller's `GIT_*`
  variables, nothing from the calling shell. the run's folder, cache
  included, goes when the run ends, stopped or not.
- the run's `.gitconfig` starts a new repository on `main`, as a mac's
  hidden system settings do, and game's own test fixtures say `-b main`
  where they make one.
- `mutants` says first what its workers can reach and where.
- `mutants` builds what a suite needs before it times the suite, because
  the run's cache starts empty.
- `operation.md` and the readme say what workers can reach, give a
  `docker run` line for a stricter box, and state the rule for a
  project's own tests.
- lanes: mutation runs and test suites take turns for the machine. `game
  mutants` and its bench wait for the mutants lane; `game check`, `game
  cover`, and the check in a release or verify wait for the tests lane.
- each queue has one lane open. a lane is a lock file, so no two runs
  share one; a file `most` in a queue's folder lowers how many it opens,
  and never raises it past three.
- the run at the head of the line measures the machine for a minute when
  every lane is taken, and opens another, up to three, when the load stays
  under the cores and half the memory stays free. it is told either way,
  with the numbers.
- a run that waits is told who has the lane, how far along that run is,
  and about when it starts, from that run's progress, its estimate, or how
  long its tree took last time. it is told again as runs ahead end, and
  once more when its lane opens.
- the run at the head is woken when the first lane is let go; a second or
  third lane that comes free is found when it next measures.
- `game lanes`: both queues, the runs in them and the runs waiting.
- a run killed outright lets go of its lane; the next run clears its
  ticket, and the folder a mutation run names in it and marked as its
  own: its copies of the tree, its home and its build cache. operation.md
  says how the lanes work.

## v0.4.6 05 nov

- `lint abbreviations A B`: the capitals a project may write in comments
  and docs, beside the ones game allows everywhere. a line adds to those
  before it, and a stack merges its members' lists. a word that is not
  capitals is refused, naming it.
- fixed `--who`

## v0.4.5

- fixed false positive for session ids in sweep

## v0.4.4

- fixed bug where ooms discarded mutants run
- removed mutant trees as run progresses

## v0.4.3

- one regression in pzm

## v0.4.2

- moved all the non-golang targets out to `dismay`
- refactored after updating pzm to v0.1.2
- pzm reads the grammar of `~/.config/game/config` and `.game` into a type
  game declares. game keeps what the lines mean. a file with bad lines is
  refused whole, every line named as `file:line: key: why`.
- the words on a line are counted before game reads them, so a line with
  too few is refused in pzm's words: `stack: this key takes 2 to 3 words,
  and this line has 1`.
- what game used to take and pzm refuses: an upper case key, where game
  lowercased it; and `key=value` with no spaces, which is one word and no
  key (`key = value` still reads).
- also refused: a block indented with tabs on one line and spaces on the
  next; `author`, `license`, `words`, `name` or `rapid` said twice in one
  file, and `road` or `dist` twice in one block.
- also refused: a directory with a space in it on a `target` or `run`
  line; `::` without a space on each side; a `name` or `project` of more
  than one word.

- the C, Objective-C, Swift and Xcode verbs are gone from game and are now
  in dismay: `build-c`, `build-xcode`, `fuzz`, `race`, `mutants mutate-c`,
  `mutate-xcode` and `mutate-text`, `cover c` and `cover xcode`, `aslr c` and
  `aslr xcode`, `leaks c` and `leaks xcode`, `harden xcode`.

- so are the Mach-O, semgrep and native-source layers of `harden`, the
  flags only those verbs took, and the native source rules of `lint harden`.
  game's Go modes stay: bare `cover`, `aslr go`, `leaks go`, and `harden`
  over Go source and modules.

- `cover N` in your config is a coverage floor for every project. `game
  check` measures each Go package after the tests, the way `game cover`
  does, and fails one under the floor, naming it, its percentage and its
  first uncovered lines.
- a project's `.game` may say `cover M` with M at least N. a lower M is
  refused, naming both numbers and both files. with no `cover` line
  anywhere there is no floor.
- files with the "Code generated ... DO NOT EDIT." header, and packages
  with no statements, are left out of the floor.
- `cover allow FILE REASON` in a `.game` leaves one file out of the floor.
  the reason is required. `game check` prints every allowed file and its
  reason on every run.
- `game cover --html` writes the html report and prints its path.
- `game sweep -- --help` no longer hands `--help` to git log: a revision
  that begins with a hyphen is refused. `game sweep --help` prints sweep's
  own help on pzm; a game built before pzm passed it to git log.
- `version` and `help-claude` are gone. `game --age` says which commit this
  is, `game --who` who built it and `game --agent-help` how to use it.
- a flag is declared once and pzm parses it. an unknown flag, a missing
  value, a flag given twice or a list with an empty item is refused by pzm,
  with exit 2 and nothing run.
- `--with` is one flag with commas: `--with a,b`. giving it twice is refused.
- `build` refuses `--from`, `--parallel` and `--here` unless it is
  `build stack`. `release` refuses a flag its form does not take.
- a config that cannot be read, or a missing setting, exits 1 as any verb
  that failed does. no word at all prints the help and exits 0.

## v0.4.1, 2026-10-27

this is an interim release on the way to v0.5.0.

new capabilities include hardening, and and assorted additional non-go targets
(c, objc, swift) that were necessary to build xnu and a stub for fseventsd.
these are not going to be supported long-term, but serve as a good way to
mature the rest of the game codebase.

this release is built on `puzzlemouth` (`pzm`, which so far is unreleased). if
you want a version of game not built on pzm, please use v0.4.0.

## game v0.4.1

new verbs:

- mutants changes the source one small thing at a time and runs the tests
  against each change. what survives is listed and is the exit code.
- mutants takes --workers, --timeout, --only and --again.
  it takes --report and --bench. --bench says how long a run would take and
  stops.
- .mutants beside .game names the changes that make no difference, one per
  line as NAME :: WHY.
- each survivor and timeout is printed the moment it is decided.
- SIGINT or SIGTERM stops the run. it still writes the report, marked partial.
  the exit code is nonzero.
- --timeout under twice the time of the unchanged suite is refused. the
  message gives a timeout to use.
- the copies of the tree go in `$TMPDIR`, or in the user cache folder when
  `$TMPDIR` is under /var/folders. Xcode does not measure coverage there.
- mutants mutate-c, mutate-xcode and mutate-text reach C, Swift and any other
  file. they call Mull, Muter and universalmutator. each must be installed.
- build-c builds C sources into bin/ with cc. the result is signed ad hoc for
  the hardened runtime. the flags are:
  - C11 and -O2.
  - -Wall -Wextra -Werror -pedantic.
  - PIE and stack protection.
- build-xcode builds a scheme into bin/ with the hardened settings applied
  over the project's own. it takes -configuration and -destination.
  it takes -project or -workspace.
- build-c and build-xcode take -with to fetch theft, fox or swiftqc. each is
  pinned to one commit and one checksum, and a tarball that does not match is
  refused.
- cover reports coverage file by file and exits nonzero when a file is below
  100%. it covers Go with no argument. `cover c` covers C.
  `cover xcode -scheme S` covers Xcode.
- fuzz runs a libFuzzer target built from C or Objective-C. what crashes it is
  kept in bin/.fuzz/. fuzz xcode says Swift has no fuzzer on macOS.
- race builds C or Objective-C with the thread sanitizer, or runs an Xcode
  scheme's tests with it. any race fails the run.
- aslr checks that the built binaries are position-independent. with no
  argument it checks every Mach-O in bin/.
- leaks runs a program under the address sanitizer, then under leaks. it
  takes c, xcode or go.
- harden audits source, binaries and modules. harden xcode -scheme S adds the
  scheme's build settings and runs the Xcode analyzer.
- harden runs gosec, govulncheck and semgrep. tools that are missing count
  as findings. they never pass.
- patch lays a stack member's patches on a fresh clone in bin/patch. the series
  lands whole or not at all. --dry only says whether each patch would land.
- who, also called history, says who made the last release on dist and who
  made the last three commits. it reads the signature line at the end of each
  message.
- help-claude prints a short guide for an agent new to game.
- game and every verb take --help. --agent-help prints the same for an agent.
  most verbs take --dry-run, which says what the verb would do and does
  nothing. every verb is also spelled --VERB.
- doc/getting-started.md and doc/hardening.md are new.

release:

- `lint harden` in .game turns on the hardening source rules. the release then
  builds every cmd/* fresh and audits the binaries. any finding refuses it.
  verify does the same for a stack member. --i-mean-it overrides it and says
  so.
- release push sends the main commit and the tag in one atomic push.
- release push asks git where dist goes before it decides the dist is local.
- release stack vets and tests the assembled modules before it keeps the
  ref. it holds the stack to every rule a release is held to.
- release stack lays each member's patches. members can also omit what
  their own .game omits.
- stack lines may end in `theirs` for a member that is someone else's code.
  that member is held to its own lint rules and not to ours.
- `patches DIR` in .game says where a stack keeps its patches when they are
  not in the member's own repository. unreadable places are errors.
- stack builds retry a member that fails on the network up to three times.
  other failures are tried once.
- stack builds read each member as the stack leaves it, and read its .game
  once.

lint:

- the lint has four rules for comments that are not plain:
  - chain flags chained clauses.
  - commas flags too many commas.
  - opener flags comments that open on an article.
  - history flags a comment that tells the code's past.
- noqa on a line lets it off every rule.
- `rapid checks N` in .game sets how many checks each property test runs under
  game check.
- game check formats with the gofmt of the toolchain the module builds with,
  not the one first on PATH.
- when a module asks for a newer go than game was built with, the parse error
  says which two versions and tells you to rebuild game.
- the vim syntax file knows the new config keys and lint rules.

builds:

- game build stamps who built each binary and the sessions named in recent
  commits. `--who` on a built tool reads them back, and operation.md says
  what a build is and is not stamped with.
- game build signs Go binaries ad hoc on a Mac.
- clean leaves a go.work.sum that git tracks.
- game builds with puzzlemouth.
- exit code 2 means a word game cannot start on, or a config it cannot read.
  exit code 1 means the verb failed.

fixes:

- the sweep reads file names and the bytes of every file.
- the never-words list is read whole, or the sweep says why it could not.
- the Go audit reports a file it cannot read. it used to pass over it.
- mutants past the timeout are reported as timed out and not as killed.
- stack build fails with a message for a member given no child.
  it no longer panics.
- git is not run for a repository that has no directory.
- bounce counts one commit as that commit's lines, and a merge as the lines it
  brought in.
- sticky treats a tree ahead of the road as ahead and not diverged.

removals:

- unused exported names are gone from the internal packages. no caller
  outside the repository is affected.

internal:

- git is run through one runner. tests for repo, bounce and sweep run on an
  in-memory git.
- tests run in parallel and use generated mocks.
