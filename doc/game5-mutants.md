# mutants: a sampled run, and reasons beside their code

this is for whoever is running `game mutants --sample`, or reading what
one printed, and wants to know what ran and why it stopped. how the
estimate and its interval are made is in `doc/game5-sample.md`; this
says how the run uses them.

## Engines

`game mutants` selects the Game engine by default. Use `--engine game`
or `--engine gomutants` to pin an engine for a comparison. Both use
Game's configured mutants lane.

Select package directories with `--package DIR[,DIR...]`. Both engines
accept `--workers`, `--report` and `--no-cache`. For a cold run,
`--no-cache` skips reading and writing mutation verdicts. Go's build
cache is independent.

    game mutants --engine game --package session --workers 2 \
        --no-cache --report game-session.txt
    game mutants --engine gomutants --package session --workers 2 \
        --no-cache --report gomutants-session.json

Game installs the pinned gomutants command in its user cache on the first
run and reuses it on later runs. Installation uses the Go toolchain and
its usual module download settings.

Each selected Go module is run from
its root with `GOWORK=off`. Gomutants runs tests in the working tree,
applies mutations through Go overlays, and reads `.gomutants.yml` when
present.

Its verdict cache is separate for each module directory and
gomutants version. It uses its own operators, ignores, timeout policy,
and scoring. Game's `.mutants` reasons and stored evidence belong to
the Game engine.

Gomutants accepts `--integration` to include tests that import the
mutated package, `--mutator` to select a comma-separated list of
operators, `--mutant-id` to rerun an ID from a report, `--changed-since`
to restrict changes to lines changed since a Git ref, and

`--detect-equivalent` to check whether a survivor compiles to identical
assembly. Game's `--only`, `--again`, `--bench`, sampling flags, and
fixed `--timeout` apply to the Game engine.

The gomutants report is upstream JSON for one module. For several
modules, Game writes a JSON object whose `modules` array contains each
available report with its project-relative `directory`.

Game publishes
the report on a completed run with survivors and exits nonzero for
survivors or infrastructure failures.

## a sampled run

    game mutants --sample
    game mutants --sample --within 2 --budget 600 --seed 7

- `--sample` runs a sample, not every mutant. without it the run is
  the census, every mutant, as it always was: the same lines, the same
  report.
- `--within N` stops a package when its interval is N points either
  way. five unless said.
- `--budget SECONDS` stops when that many seconds of mutant runs are
  spent, over the whole run. with `--budget 0` the workers take one
  mutant each, and none starts once the first has finished.
- `--seed N` is the draw's seed. without it the seed is taken from the
  clock and said: in the line on stderr that counts the mutants, and
  in every estimate line. give it back with `--seed` to make the same run again.
- `--whole` draws the run as one population: mutants from every package
  in one draw, and the run stops when its own interval is within
  `--within`. see `doc/game5-mscore.md`.

these are refused, before anything is read or run, each with what to
do instead:

- `--within`, `--budget`, `--seed` or `--whole` without `--sample`:
  they shape a sample, and there is none.
- `--sample` with `--again`: `--again` names the mutants to run, a
  sample draws them. run `--again` alone on the report's survivors.
- `--sample` with `--bench`: a bench runs no mutants.

`--only` narrows the mutants before the draw, as it narrows the census.

## what a sampled run does

the run lists every mutant and runs each package's unchanged suite as
the census does. then, for each package with a passing suite:

1. its mutants are handed to the draw with their function (the file
   and the function's name) and their operator, the kind of change:
   arithmetic, comparison, sign, literal, call, negate or empty.
2. the draw gives the order to run them in, from the seed.
3. mutants are started in that order, package after package, at the
   workers asked.
4. each outcome is recorded as it finishes. killed, survived and timed
   out (counted killed, and so said) are in the score. one that would
   not build, one `.mutants` lets by and a broken one are outside it.
5. after each record the package is asked whether to stop, and asked
   again before each of its mutants is started. once it says stop, no
   more of that package's mutants start.

workers finish out of order. those already running when a package
stops finish and are recorded. so a package's sample is a prefix of
its order, plus at most workers less one more.

the interval was measured on prefixes only; see "what it does not
promise" in `doc/game5-sample.md`.

the budget is the seconds each mutant's test run took, by the clock,
added up across workers. it counts every mutant of the run, in every
package. once it is spent every package still to start stops for
`budget`, having run nothing, and its line says `no score yet`.

## what it prints

after the tally, one line per package, then one for the whole run:

    sample: internal/sweep: 99.1% (97.8 to 99.7), 212 of 3,333 run,
      stopped: interval, seed 7
    sample: the run: 98.7% (97.0 to 99.5), 260 of 4,120 run,
      stopped: interval, seed 7

each is one line; they are broken here to fit. a package at the root
of the module is named `.`.

with `--whole`, a package's line says `so far; not stopped on` in place
of its reason, unless it ran every mutant; the run's line says why the
run stopped.

the line reads as `doc/game5-sample.md` says. the whole run's line is
made from every outcome recorded, as one population over all the
packages' functions. it says:

- `every mutant` when every package ran every mutant;
- `budget` when any package stopped for the budget;
- `running` when the run was interrupted before every package stopped;
- `interval` otherwise.

the tally, survivors and verdict are the census's, over the mutants
that ran. a survivor is a survivor: it fails the run, and it wants a
test or a line in `.mutants`, as in the census.

## the report

when the run ends, the report file starts with the sample lines, each
beginning `sample:`, then has one line per mutant that ran. a run that
was interrupted says so first, as the census does.

mutants the sample did not start are not in the report. every
survivor found is in it, so `--again` on it runs those survivors again,
the same as for a census report.

while the run goes, the report fills as each mutant finishes, as the
census's does.

## the command

    game mutants

is the command, and it does the right thing with no flag. flags narrow
it or override it.

- the workers are the processors game may use (`GOMAXPROCS`, which the
  dotfile's limit holds) less two, and one at the least.

- each package's unchanged suite runs first, with no limit at all (go
  test is given `-timeout 0`; Ctrl-C stops it), and its time is
  measured. its mutants have twice that time, and not less than ten
  seconds, and the run says each package's time as it starts.

- a mutant that runs past it counts as killed, and is labelled
  `timed out` in the report. the tally says `killed N (M by timeout)`.

- every mutant's outcome is filed in the evidence store the moment it
  finishes: see "a mutant's outcome" in `doc/game5-evidence.md`. a run
  that is stopped or killed has kept every outcome it finished.

- run it again, after a stop, a kill or a night, and it reuses every
  outcome filed under a key that still holds (killed, timed out,
  survived and unbuildable; broken runs again). it says `reused N,
  running M`, and runs only the rest.

- a package whose tests fail unchanged is not run, and the run fails,
  naming the failing tests, or saying that the package did not build.
  any package that could not be run makes the run exit nonzero.

- the run's last line says where the outcomes are and how many were
  filed and reused, and any outcomes not filed for want of a key.

## flags that narrow

`--package planet,scene/generate` limits the run to those packages. a
name is a package's directory from the module root, exactly as the run's
own lines name it (`.` is the root), never a pattern. one that is no
package is refused before anything runs, with the nearest names.

`--only REGEXP` narrows the mutants by file:function, within the
packages selected, or within all.

`--again` with no path runs the survivors the store holds: for each
package, across every run it has outcomes from, a mutant's newest
outcome decides, so a short run stopped later does not hide an older
full run's survivors, and a mutant a later run killed is not one.

it says how many came from which run. `--again PATH` reads a report
file, as it always did, including one a build before this wrote.

## flags that override

`--workers N` is the number of mutants at once.

`--timeout DURATION` gives every package the same time in place of its
measured one; it must be at least twice the dearest suite's, or the run
refuses to start and says the timeout to give.

`--report PATH` is an extra copy of the report for people, written as
the run goes. without it no file is written outside the store.

the progress lines, every fifty mutants and after a quiet spell, say
`about` how much time is left in a census. in a sample they say `at
most`: the estimate counts every mutant as running, and a sample stops
when its interval or its budget says.

## where it is in the code

`internal/mutants/run.go` has one runner for both. what decides the
order and the stop is a `pace`: the census is every mutant in listing
order, never stopping early; the sample is in `sampled.go`.

the runner starts mutants as workers free up, asking the pace for the
next one, and gives each outcome back to it. only a sample reads the
clock around each mutant; the census does not.

## what the pace is held to

the tests draw made-up kept mutants and outcomes, and run no real go
test. at any worker count, in any order the workers finish:

- a pace that runs every mutant ends with the census's counts, in
  every package. a sample given an interval no partial run meets is
  one.
- a sample hands no mutant out twice, and none after it has said stop
  for that mutant's package, or with `--whole` for the run.
- the census hands out every mutant once, in listing order.
- a score filed for a package never has more run than total, a low
  above the score or a high below it, at any point in a run.

they are in `internal/mutants/pace_prop_internal_test.go`, each with a
copy that breaks the property on purpose.

## if it goes wrong

- the run stops sooner than expected: read the reason on the line. a
  `budget` there means the seconds ran out; raise `--budget` or leave
  it off.
- two runs with one seed differ: with more than one worker, which
  in-flight mutants finish before a stop is down to timing. the order
  is the same; the tail may not be. use `--workers 1` to make a run
  again exactly.
- a `--budget` stop is by the clock, and is not made again exactly by
  anything.

## a survivor's reason beside its code

the reasons a surviving mutant is let by were one file, `.mutants` at
the repository root, of `NAME :: WHY` lines. they can now also sit
beside the code they are about, one file per source file:

    internal/sweep/never.go
    .game5/testing/mutants/internal/sweep/never.game

the file holds the same `NAME :: WHY` lines, and `#` starts a comment.
a NAME may leave off the source file's path, since the file's own path
says it:

    found: if never.Empty() { return false } => if never.Empty() { } :: why

is the same reason as the `.mutants` line that begins
`internal/sweep/never.go found: ...`.

- both are read. `.mutants` alone works as it always did.
- a reason given in both, or in two files, is warned about, naming both
  files, and stands once: the first read wins, `.mutants` first, then
  the files under `testing/mutants/` in path order.
- a file under `testing/mutants/` whose source file is gone is warned
  about and not read. move or remove it.
- a line that is not `NAME :: WHY` is refused, as in `.mutants`, with
  the file and line.
- `.game5/testing/mutants/` is written by people and committed. it is
  not one of the folders the results store marks out of git with a
  `.gitignore`, and `evidence.Ignore` refuses it.

warnings are printed before the tally, each beginning `warning:`. they
do not fail the run.

## a stale reason

a reason under `testing/mutants/` is stale when the function it names
has changed since the commit that last wrote its line. the run asks
git:

1. `git blame --porcelain` on the reason file gives each line's commit.
   a line not yet committed is not checked.
2. `git show COMMIT:SOURCE` gives the source file as it was then.
3. the function's text then is compared with its text in the working
   tree now. `package` stands for everything in the file that is not a
   function.
   a source file that was not there at that commit counts as changed.

a stale reason is warned about, with the line, the function and the
commit, and still applied. read it again; if it still holds, reword the
line so a new commit writes it, since blame follows the text.

if git cannot answer, as for a reason file not yet committed, that is
warned about once for the file.

a reason that names a change the source no longer has is reported as
`stale:` after the run, as a `.mutants` line is. the line names the file
the reason was read from: `.mutants`, or the file under
`.game5/testing/mutants/`.

`.mutants` is not checked for staleness; it is read as it always was.
the check runs only when the run is given git, which `game mutants`
does.
