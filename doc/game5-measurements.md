# game5: what was measured, 13 november

seven questions were asked before any verb was built, so that what was
built went where the time is. all of it was measured on game itself,
on one machine of 16 cores, with go 1.27.3 and a go cache of its own.

other work ran beside most runs; each number has the load beside it,
and a number taken at a load over 10 is an upper bound, not a clean
one.

the logs are not in the repository. the commands are here so a run
can be made again.

## the baseline

`game check` on game, with the binary built from this tree.

| run                         | seconds | cached   | load |
| --------------------------- | ------- | -------- | ---- |
| first, at `78df369`         | 246     | 0 of 18  | 7    |
| nothing changed             | 61      | 18 of 18 | 15   |
| first, at `ec9571d`         | 291     | 0 of 22  | 12   |
| nothing changed             | 8       | 22 of 22 | 25   |
| nothing changed, again      | 8       | 22 of 22 | 22   |

the 61 seconds was a wait: check takes a tests lane, and the lane was
held by another clone's tests. the work of a check with nothing
changed is 8 seconds.

a check with a build that does not hold the rapid fix (`4d715de`)
took 221 seconds with nothing changed and cached 9 of 18: every
package whose tests import rapid ran again.

## 1. where the time goes, per test

`go test -json -count=1` over the module, rapid at 1,000 checks: 251
seconds.

| package            | wall seconds | tests |
| ------------------ | ------------ | ----- |
| `internal/mutants` | 250          | 88    |
| `cmd/game`         | 142          | 559   |
| `internal/release` | 38           | 97    |
| `internal/lint`    | 19           | 104   |
| every other        | under 8 each |       |

the time is in tests that run real mutants. nearly all of
`internal/mutants` is that. in `cmd/game`, nine tests named
`TestMutants...` are about 230 of its 476 test-seconds; the slowest
is 40 seconds.

## 2. why a result is not reused

- a test flag go does not know forbids the cache. `-rapid.checks` was
  one; the fix passes the count in the environment and names it in
  the link flags.
- a test with real go pins that go keeps one result for each count
  (`TestGoKeepsOneCachedResultForEachRapidCount`).
- go keys a test on every environment variable it reads. a test that
  reads the whole environment makes the whole environment its key.
- asking go why it missed, with `GODEBUG=gocachetest=1`, made the
  whole suite run again (285 seconds): the tests read the variable
  that was set to watch them.
- under that variable one test failed,
  `TestReleaseStackRefusesAMemberWhoseTestsFail`. it is not robust to
  go writing on stderr.
- go keys a test on its binary, not its source. a comment added to a
  source file gave 22 of 22 cached. game5's key is the source, so
  `status` calls such a package stale, and the check that follows
  costs nothing.

## 3. building against running

`go test -count=1 -run '^$' ./...` builds and links every test binary
and runs no test: 1 second with nothing changed, and 1 second after a
comment was added to `internal/count`, which every package links.

building is not where game's time is. a change that alters compiled
code was not timed.

## 4. parallel work

the whole suite, fresh.

| `-p`    | `GOMAXPROCS` | seconds | load at start |
| ------- | ------------ | ------- | ------------- |
| default | default      | 251     | 20            |
| 4       | default      | 358     | 7             |
| default | 2            | 358     | 5             |
| 1       | 2            | 728     | 15            |

`internal/mutants` alone is 250 seconds, so no setting of `-p` goes
below it: the floor is the longest package. the two 358 second rows
are equal to the second and may share a cause not found here.

## 5. how far a change reaches

over the last 50 commits that were not merges, by the files each
changed and the packages go says link them (today's graph used for
every commit):

- a commit reaches 4 of 18 test packages at the median, 9 at the 90th
  percentile, 14 at most. six reach none: documents only.
- `cmd/game` is reached by 44 of 50 commits. `internal/mutants` by 10.
- a commit that changes only `go.mod` reaches nothing by files. the
  versions of linked modules are a key input for that reason.

packages are fine enough for everything but `cmd/game`, which nearly
every commit reaches and which holds 142 seconds of tests, most of
them the nine that run mutants.

selection by function, or moving those nine out of `cmd/game`, is
what would spare them.

`go list -deps -test -json ./...` takes 0.3 seconds here.

## 6. game's own cost

with everything cached, a check is 8 seconds. `gofmt -l .`, `go vet
./...` and `go list` are under a second each when timed alone. the
keys for all 22 packages take 0.25 seconds. `game status` answers in
0.2 seconds.

## 7. what a mutant costs

- `internal/count`: 9 mutants, 9 killed, 6 seconds at 4 workers.
- `game mutants --bench` puts a census of game at 2 hours 52 minutes
  at most at 2 workers, and 43 minutes at 8.
- the bench could not run two suites as it copies them, `cmd/game`
  and `internal/mutants`, so nothing is known there by this run.
- on simulated populations shaped like a measured package of 3,333
  mutants at a score of 99.4%, the sample stops after about 94
  mutants with the interval holding the true score in 99.9% of
  draws: about one run in 35 (`doc/game5-sample.md`).
- checked against a real census, on celestial-data at `bd323c7`, where
  every mutant gives 99.4% (2,828 killed, 16 survived) in 788 seconds:
  `game mutants --sample --seed 13` at 8 workers gave 99.6% (98.8 to
  99.8) in 213 seconds. the interval holds the census.
- the saving there was small: 2,245 of 3,333 mutants ran. each of the
  41 packages is sampled to its own interval, and a package of few
  mutants runs nearly all of them; 8 ran every one.
- one interval for the whole repository stops far sooner. `game
  mutants --sample --whole --seed 13` there ran 66 of 3,333 mutants
  in 38 seconds and gave 100.0% (91.1 to 100.0): no survivor was
  drawn, and the interval still holds the census.
- that is one run in 50, for a statement about the repository and
  not about any one package: its per-package lines are wide, as
  `.`: 100.0% (61.2 to 100.0) from 10 of 299.

## what `status` said, end to end

at `ec9571d`, after one check: 22 current. then, running nothing:

| change                                  | stale    | cost said |
| --------------------------------------- | -------- | --------- |
| a line added to `internal/count`        | 22 of 22 | 595 s     |
| a line added to `internal/signature`    | 2 of 22  | 158 s     |
| both put back                           | 0        |           |

`internal/signature` is linked by itself and by `cmd/game`, and those
two are the two it named. putting a file back needs no run: the
earlier record is still filed under the earlier key.

## how to run them again

    go build -o bin/game5 ./cmd/game
    bin/game5 check; bin/game5 check; bin/game5 status
    go test -json -count=1 -ldflags=-X=game.rapidChecks=1000 ./...
    go test -count=1 -p 1 -ldflags=-X=game.rapidChecks=1000 ./...
    go test -count=1 -run '^$' ./...
    game mutants --bench

with `RAPID_CHECKS=1000` set for the go test lines, and `GOMAXPROCS`
as the table says.

## `check --stale`, end to end

on game, with other work running beside it at loads of 11 to 43, so
the seconds show what ran and not how fast:

| run                 | packages run | seconds |
| ------------------- | ------------ | ------- |
| first               | 9 of 23      | 424     |
| again               | 1            | 532     |
| one file changed    | 2            | 183     |
| put back            | 0            | 57      |
| `check`, no flag    | all, cached  | 65      |

the first run failed in `internal/mutants`: one test,
`TestACensusSaysNoSample`, passed its bound of 30 seconds at a load of
43. alone it takes 5 seconds and passed 30 times of 30. the second run
ran that package again, since a failure is never current.

## `reach`, on `cmd/game`

collected once: 602 tests, each run alone, 397 seconds at 8 workers.
then, running nothing, a change to the body of one function reaches:

| function changed                         | tests reached |
| ---------------------------------------- | ------------- |
| `percent` in `cmd/game/status.go`        | 6 of 602      |
| `tell` in `cmd/game/convert.go`          | 9             |
| `Options.Holding` in `internal/mutants`  | 26            |

a test that fails when run alone is kept as reaching everything. one
did in that collection; in a second, taken at a load of 16, seven
did, and the same change read 15 of 616.

the cause of the one was found. at the time, `go.mod` asked for go 1.27.3
and the go on the path was 1.26. when a lone test binary starts go with its
home set to an empty folder, go fetches the toolchain there.

the collection now gives each test the go the build ran under. after
that: 641 of 641 tests pass alone, in 310 seconds at 4 workers, and a
change to the body of `percent` reaches 8 tests and 3.4 seconds of
1,502. the seven at a load of 16 were not looked into further.
