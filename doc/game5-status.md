# status: what needs testing now

this is for whoever wants to know which packages a change needs tested,
or why `game status` calls a package stale. the code is
`cmd/game/status.go`, and `cmd/game/filing.go` for what check files.

## game status

`game status` runs no test and writes nothing. it makes the key of every
package of the module that has tests (see game5-keys.md), looks each up
in the store (see game5-evidence.md), and prints one line a package:

    PACKAGE        STATE         LAST     COVER      COST  RAPID  MUTATION
    cmd/game       current       passed   81.2%     134 s  rapid  99.4%
    internal/keys  stale         passed   97.0%     0.4 s  rapid  -
      moved: Source internal/keys/for.go
    internal/x     never tested
    1 current, 1 stale, 1 never tested; the stale about 0.4 s to run

- **current**: a record is filed under the key made now. its result,
  coverage and cost are shown. a package whose tests failed is still
  current: run again without a change, it fails again, as a
  failure under a key is never replaced by a pass.
- **stale**: nothing is filed under this key, but the package has an
  earlier record, the newest one (`Latest`). its result, coverage and
  cost are shown, and the line under it says which inputs moved, by kind
  and name: the first three, then "and N more".
- **never tested**: nothing is filed for the package at all.

a package whose key holds a linked module that is outside the tree and
has no version (another module of a go.work, a replace to a directory
outside the tree) has `, unseen module` after its state: an edit there
moves no key, so the standing is not to be trusted.

the state column is as wide as the longest. the last line counts these
packages.

the cover column is "-" when the run was not measured; cost is "-"
when go gave the result from its cache and no fresh run was filed.

rapid says, never tested or not, whether the package's tests import
rapid.

mutation is the result `game mutants` filed under the key:
`99.6% (98.8-99.8)` for a sample, `99.4%` for a census, and `-` for
none. a stale package shows the newest filed, as its other columns do.
`doc/game5-mscore.md` says more.

package names are shown under the module's path, `.` for the module's
own. the last line counts each state and adds up the cost of the stale
packages where it is known; "(N not known)" follows when some are not.

a damaged record is said on stderr as `status: <file>: <what is wrong>`
and read past. a key that cannot be made (go list fails, a file cannot
be read) is the error, and nothing is printed.

with no go.mod there are no go tests, and status says so.

## what check files

`game check` and a release's check make the keys before the tests run,
and again after them. a pass is filed only when its key is
the same both times, so a pass is never filed under the key of bytes
that were not tested.

a failure is filed under the key made before the tests, whether or not
that key moved, and whether or not the second keying could be made.
filing a failure can only make a package run, so it is always safe, and
it replaces a pass filed under that key.

go compiles a package when its group starts, not when the keys are
made, so the first keys say what the tests were meant to test and the
second say whether that held.

a package that passed, and whose key moved or that is gone, is not
filed. check says so on stderr, one line each:

    check: not filed: <package> changed while its tests ran

next time the package is stale or never tested, and runs. a package
that links a changed one moves with it. if the second keying cannot be
made, no pass is filed and check says `check: not filed: keys after
the tests: <why>`; failures are still filed.

the second keying costs about a quarter of a second. it is paid for
this.

it cannot catch a file changed and changed back inside the window, both
ways between the two keyings: the keys are equal and the bytes tested
may have been the other ones.

after the tests, each package go reported on an `ok` or `FAIL` line is
filed: passed or not, the coverage on the line when the run was
measured (negative otherwise), and the seconds on the line.

go writes a package's line at the start of a line, and only there is one
read. an indented line is a test's log: a test that runs go test itself
logs `    ok<tab>q<tab>0.1s`, and that is no result of q.

a package said both `ok` and `FAIL` in one run is filed as failed,
whichever came first.

a line that says `(cached)` has no seconds: a record already filed
under the key is left as it is, and otherwise one is filed with negative
seconds, meaning unknown. a package that failed to build is filed as
failed, cost unknown.

filing never fails a check. a store that cannot be written, or keys that
cannot be made, is said on stderr as `check: not filed: <why>`, and the
check's own result stands. `game test` and assembly's tests file
nothing.

## one description of the run

check and status key with one function, `testsAsked`: the plain group's
go test words with the cover profile's path left out (`test`, and
`-coverprofile` when measured), the config's `rapid checks` count, and
no environment variables.

a package in the rapid group is told apart by its Rapid input, which
only it has; the group's link flag and variable follow from the count.

status asks as a plain `game check` runs: measured when the config has
a cover floor. after `game check --cover` with no floor, status calls
every package stale and names `Flag flags` as what moved.

`-count=1` is not keyed: a fresh run and a cached one answer the same
question.

## what the keys do not see

go's test cache also keys on each environment variable a test reads and
each file it opens; a test that calls `os.Environ()` keys on all of it.
game's keys are advice and go's cache is the judge: status may call a
package current that go will run again.

## check and cover, hardened

a measured check removes `bin/.cover/go-rapid.out`, `go-plain.out`,
`go.out` and `go.html` before the groups run, and for a nested module
its own profiles, `html.out` and its `html-` part and `go-` report. a
profile read afterwards is one this run wrote, even over an old file.

a group that passed and wrote none is named. a link at any of those
names is removed, and what it pointed at is left alone.

bin and bin/.cover are made, cleared, and the merged profile read and
written, through a root on the checkout. a checkout whose bin or
bin/.cover is a link that leaves the tree is refused before the tests
run, and so is an absolute link, even one that points back inside.

a cover floor with a merged profile that names no file fails with
`cover: a floor is set but the tests measured no file`, and points at
`bin/.cover/go.out` and at whether go test ran any package of the
module. with no floor an empty profile is still nothing to say.

go keeps one cached test result for each rapid count, as `command`
says: the count is in the environment and named in `-ldflags`, so the
test binary differs per count.

`checkcache_test.go` runs go in a module and cache under `t.TempDir()`
to show it (10, 10 cached, 500, 500 cached, 10 cached). it also shows
what the flag is for: without it, a package reading the variable as it
starts is answered from the cache with the count of the first run.

## check --stale

`game check --stale` runs only the packages whose tests need running.
without the flag `game check` is as it was: every package is handed to
go, and go's cache answers for what it can.

it makes the keys before the tests, as check does, and asks the store.
a package is skipped when a record is filed under its key and that
record passed.

every other package with tests is run: stale, never tested, and
current but failed (a failure that was filed is never skipped: its key
never reads as passed again). so is a package with tests that has no
key. they run in the same two groups as now, rapid and plain.

what is skipped is said on one line:

    check: 12 current, not run: go would give them from its cache

and the names follow in brackets when there are five or fewer. when
nothing is left to run, check says `check: nothing stale, so no go test
run` and runs no go test. gofmt and vet run as they always do.

the rule above the others: check never says, or acts on, "this does not
need running" when it does. it skips only on a key it can see, and
fails when a skipped package turns out to have changed (above). where
it cannot be sure, it runs everything and says why on one line:

- a cover floor is set. a floor is judged on the merged profile of a
  whole run, so every package runs: `check: a cover floor is set, which
  is judged on every package; running all`.
- `--cover` or `--html` is given. the report is of a whole run, so every
  package runs, and check says so.
- the keys cannot be made: no package is keyed, so every package runs.
- the store cannot be opened: `check: --stale: <why>; running all`.
- go list names no package with tests: the ordinary run.
- a record that cannot be read is not a pass; its package runs.
- the key holds a linked module outside the tree with no version (the
  status column says `unseen module`): edits there move no key, so the
  package always runs, and is not counted among those not run.

records are filed for what ran, as now. a skipped package files
nothing.

the skip is decided from the keys made before the tests, and the tests
can take minutes. so after them check keys every package again, the
skipped ones too. a skipped package whose key moved, or that is gone,
fails the check, one line each on stderr:

    check: <package> was not run as current, and changed while the
    others ran: run check again

go would have run it. if the keys cannot be made again, a check that
skipped anything fails the same way, with one line that says why:

    check: <n> packages were not run as current, and cannot be checked
    again: keys after the tests: <why>: run check again

a check that skipped nothing is as it was. when the tests failed too,
their error is the one check gives.

a release asks go about every package, allowing go's test cache to answer.
`game release TAG --fresh` requests fresh tests; verify also runs fresh.
neither uses the `--stale` shortcut.

`--stale` trusts the keys, and "what the keys do not see" above is
its limit: a test that reads a variable or a file outside its package
and testdata can be skipped when go would have run it, and check does
not see that.

what it does see is a key that moved while the tests ran, and a linked
module with no version.

before a push, run `check` without the flag; it asks go about every
package.
