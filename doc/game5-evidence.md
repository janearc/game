# evidence: where results are kept

this is for whoever is asking where game keeps a package's test result,
or why a result was not given back. the code is `internal/evidence`.

## what it keeps

one record per key (see game5-keys.md), inside the project, under
`.game5/testing/results/<import path>/<sum>.json`. the import path is
folders.

a record holds the key with all its inputs, whether it passed, what
the run cost in seconds, statement coverage in percent (negative is
unknown), the go version, and when it ran.

the caller gives `Seconds` and `When`. the package has no clock.

## the rules

- a record is never edited, with one exception below. a changed input
  is a new key and a new file; the old file stays, so returning to an
  earlier state needs no run. `Put` of a key already filed leaves the
  first and returns nil. an unreadable filed record is replaced.
- a failure replaces a pass, and nothing replaces a failure. `Put` of a
  failure over a filed pass files it, whole or not at all; a pass over
  a pass, and anything over a failure, leaves the first. a key whose
  failure was filed is never called passed, so its package always runs.
- that holds only for a failure that reached the store. check files
  every failure go reported, under the key made before the tests, moved
  or not. a failure go never reported (a killed run, a package missing
  from its output) is not filed, and a pass under that key stands.
- why: a flaky test may pass once. a later failed run under the same
  key must not be hidden by it: `status` would say "current, passed"
  and `check --stale` would skip the package.
- `Get(pkg, sum)` gives that record. `Latest(pkg)` gives the package's
  record with the newest `When` (equal times: the larger sum), which
  is what status compares a stale key with.
- a write is whole or absent: it goes to a temporary name in the same
  folder, then is renamed.
- a pass never replaces a file. its temporary file is hard linked to
  the record's name, through the `os.Root`; a link fails where a file
  is, and the pass leaves it. a failure filed between a pass's look
  and its write is kept. a failure replaces, by rename.
- the one pass that replaces is over a record that cannot be read: it
  is written by rename, as before. a failure filed there in the
  instants between is lost to it. a folder that cannot hard link
  makes a pass an error, not a file.
- every read and write goes through an `os.Root` opened on the
  repository. nothing is read or written outside it, and a symbolic
  link at `.game5/testing` that leads outside is refused, not written
  through. nothing is put in the home or cache folder.
- the first `Put` writes `.game5/testing/results/.gitignore` holding
  `*`. it never reads or edits the project's own `.gitignore`.
  `Ignore(folder)` does the same for `coverage` and `ast`.
- json is indented, with inputs sorted by kind then name, so two
  records diff. an input's kind is its number in `internal/keys`.

## a record that cannot be read

invalid json, a record whose key names another package or sum, or a
file that is not a plain file, is not a result. it is absent, and the
error returned is a `Warning` naming the file and what is wrong.
nothing is printed.

`Get` returns `ok` false with the warning. `Latest` skips that file,
and any file in the folder not named for a sum, returns the newest good
record with `ok` true, and the warnings as the error.

so: check `ok` first, then `IsWarning(err)` to tell a warning to show
from a failure to stop on. a file that cannot be read at all is a
failure, not a warning.

## a mutation result

beside a package's records, under the same sum, `game mutants` files
what it found: `<sum>.mutation.json`. it holds the score, the
interval's low and high, mutants run and in all, and survivors.

it also holds why the run stopped (`every`, `interval` or `spent`),
whether it was a sample and its seed, and when.
`doc/game5-mscore.md` says what is filed and when.

the rules are a record's, with one exception to "never edited": a
mutation result is replaced by a later `PutMutation` under the same key
that ran more mutants. one that ran as many or fewer leaves it as it is.

`GetMutation(pkg, sum)` and `LatestMutation(pkg)` read them as `Get`
and `Latest` read records: a damaged file, one for another key, or one
whose stopped is not one of the three, is absent with a `Warning`.

`Latest` passes over `.mutation.json` files without a warning, and
`LatestMutation` passes over records.

## a mutant's outcome

`game mutants` files each mutant's outcome the moment it finishes, so a
run that is stopped or killed has kept every one it finished:

    .game5/testing/results/<import path>/<sum>.mutants/<mutant sum>.json

`<sum>` is the package's test key (see game5-keys.md), made before any
mutant runs.

the mutant sum is the sha256 of that sum, the mutant's file, its
function, the text it changed and what it was changed to, and the sha256
of the whole source of the file it mutates, with the change made in it,
from the bytes the run read at its start.

two changes of the same text in one function leave two sources, so
they are two sums, and each is known across runs by its name and which
of that name it is.

the line is not in it, since it moves whenever anything above it does.

why that names everything that decides the outcome: the test key holds
the package's sources, what its tests link inside the tree, testdata,
the versions of the modules it links, flags, build settings and the go
version, so the same sum is the same tests over the same code.

it does not hold the bytes of a module replaced by a directory outside
the tree: the key names it by path alone (`(unversioned)`, see
game5-keys.md).

so the run digests what it copied from beside the tree, every path and
every file's bytes, and the digest is in the mutant sum. edit `../lib`
and the sum moves, and nothing is reused.

the tree is keyed before it is copied and keyed again once it is. a
package whose key moved between the two was keyed from other bytes
than it was copied from: the run says so and neither files nor reuses
its outcomes.

every module the run walks is keyed, nested ones too. a package with
no key has its outcomes written, one line each, to
`.game5/testing/results/unkeyed/<start>.txt`, and the last line says how
many and why.

the mutant sum adds which change was made to which file. the run
mutates the bytes it read once at its start, in copies made once then,
so an edit made while it runs does not reach a mutant, and the outcome
is filed under the key of the bytes it ran.

the file holds the outcome's state, the tests that failed on it, the
mutant's name and file and line, and when.

the rules are a record's, whole or absent and never edited, with one
exception: under one mutant sum a survived outcome is never replaced
by a later killed one, the worse stands, as a failure stands over a
pass.

a broken outcome is replaced by any other state. `killed`, `timed out`
and `unbuildable` over each other leave the first, and a survivor
replaces them.

`FileOutcome`, `GetOutcome` and `Outcomes(pkg, sum)` file and read
them, and `AllOutcomes(pkg)` gives the outcomes of a package under every
key it has any under. `Latest` and `LatestMutation` pass over the
folder.

Writers lock the package key’s outcome directory while comparing the
previous verdict and renaming the new file into place. A concurrent kill
therefore leaves a survivor in place, including when both writers upgrade
an earlier broken outcome. Other package keys have independent locks.

a later run reuses a filed killed, timed out, survived or unbuildable
outcome and does not run that mutant again. a timeout under the
package's measured limit is a kill: the tests noticed, and it is reused
until the key moves, as a kill is.

a timeout that load caused stays a kill all the same. the run does not
tell one from the other, so a package whose machine was busy when it
was run keeps its timeouts until a key moves or its outcomes are
filed anew.

a broken outcome depends on load, so it runs again.

a package whose unchanged suite could not be run is filed too, as an
outcome named `(package)` with the reason, so `game status` can say it.

## open

`Open(repo)` opens the repository and creates nothing. a repository
with no `.game5` has no records: `Get` and `Latest` say absent.
`Close` closes the root.

## limits

- two `Put`s of the same key leave one whole record, and a failure is
  never lost to a pass, except over a record that cannot be read.
  two failures of one key may land in either order.
- the key's `Sum` is trusted as given; `Get` only checks it matches the
  file's name.
