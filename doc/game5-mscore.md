# mscore: a mutation result is filed, and status shows it

this is for whoever is asking where a package's mutation score is
kept, why `game status` shows the one it does, or what `--whole`
changes in a sampled run.

how a sampled run goes is in `doc/game5-mutants.md`; where results
are kept is in `doc/game5-evidence.md`.

## the sample lines, once

a sampled run says each package's line and the run's line once on
stdout, after the tally, and writes each once at the top of the report.
`TestASampledRunSaysEachLineOnce` holds it.

a report of the lines twice on a terminal was not made again at the
commit this work began from. one package and two, a pass, a failure,
an interrupt, and a run under a pty each said every line once.

if it is seen again, note the exact command, the config, and whether
the run was inside a lane.

## a package's mutation result

after `game mutants`, census or sample, each package that has a score
is filed beside its test record, under the same key:

    .game5/testing/results/<import path>/<sum>.mutation.json

the key is made once the run has its lane and before any mutant runs,
as `game check` makes it (`testKeys` in `cmd/game/filing.go`), and
made again after the run.

a package is filed only when its key is the same both times, so a score
is never filed under the key of bytes that were not mutated.

a package whose key moved is said on stderr, one line each, and not
filed:

    mutants: not filed: <package> changed while its mutants ran

next time it has no result under its key. the second keying costs
about a quarter of a second, paid for this.

it cannot catch a file changed and changed back inside the run, both
ways between the two keyings. `game check` does the same for its test
records (see game5-status.md).

the file holds:

- the score, and the interval's low and high, in percent. a census
  has low and high equal to the score.
- run and total: the mutants run, and how many the package has.
- survivors: those that survived and no reason lets by.
- stopped: `every`, `interval` or `spent`.
- whether it was a sample, and its seed when it was.
- when the run ended.

a package is not filed when it has no score (nothing killed or
survived), or when an interrupt cut the run short before it stopped.
a census package is filed only when every mutant ran.

a run narrowed by `--only` or `--again`, and a `--bench`, file
nothing: they have no package's whole score.

filing never fails the run. keys that cannot be made, before or after
the run (`keys after the run: <why>`), or a store that cannot be
written, are said on stderr as `mutants: not filed: <why>`, and when
the second keying fails nothing is filed.

## the store's rules for it

the same as for a record: under the repository's root, whole or
absent, and a damaged file is a warning and never a result.

the one exception to "never edited": a later run under the same key
that ran more mutants replaces the earlier one. one that ran as many
or fewer leaves it.

`Latest`, which reads the test records in a package's folder, passes
over `.mutation.json` files without a warning.

## the `MUTATION` column

`game status` adds a column after `RAPID`:

    99.6% (98.8-99.8)   a sample, with its interval
    99.4%               a census
    -                   none under the current key

when the package is stale, the column shows the newest mutation result
filed for the package, as the other columns show the newest record.

a package with outcomes filed under the current key and no settled
score shows what it has so far:

    12 killed, 3 survived so far

a package never tested shows a result filed under the current key, and
nothing otherwise, as its other columns show nothing.

## `--whole`

    game mutants --sample --whole

without it each package is sampled until its own interval is within
`--within`. with it the run is one population: mutants from every
package in one draw, run in that draw's order.

it stops when the run's interval is within `--within`, or the budget
is spent, or every mutant has run.

each package's line is still said. it says what that package has so
far and `so far; not stopped on`, unless the package ran every mutant.

a package filed from a whole run is filed with the run's reason: it
stopped because the run did. its interval is its own, and may be wide.

`--whole` without `--sample` is refused, as `--within` is.
