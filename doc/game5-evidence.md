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
