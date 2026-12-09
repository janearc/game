# fingerprint: what a release was made of

this is for whoever wants a release to carry a record of itself: how
much go and how many tests each package held, how much of it the tests
ran, and that they passed.

the code is `internal/fingerprint` (counting,
building, rendering; no printing, no clock) and `cmd/game/fingerprint.go`
(the verb and the release's step).

"signature" is taken: `game signature` counts lines, and
`cmd/game/build_signature.go` signs builds. this is the fingerprint.

## the two ways to get one

    game fingerprint          run the tests with coverage, print it
    game release TAG          the same run, as the release's test step,
                              and the release carries the fingerprint

`game release` runs the tests exactly as `game check --cover` does: the
same `go test` words, the same profile path. go keys its cache on the
words, so a check that passed at a commit leaves the release's tests
cached.

before this, a release ran them without a profile and ran every
package again. a failing test refuses the release as it always did, and
no fingerprint is made of a tree whose tests failed.

the fingerprint ships in the release: the release commit is the checked
commit's tree with `.game5/metrics/fingerprint-TAG.txt` added (a `/` in
a tag becomes `-`). its `commit` and `tree` lines are the checked
commit's, not the release tree's.

nothing is written in the working tree, so after `game release` it is
as clean as before, and a `.gitignore` need not name the file. a
fingerprint an older game left in the tree is not counted as a change.

an earlier release's fingerprint is read from its tag: `git show
TAG:.game5/metrics/fingerprint-TAG.txt`, on dist.

## what is in it

per Go package (a directory with Go or Go test lines; `testdata`, dot
and underscore directories are not packages to go and are left out):

- lines of Go, and lines of Go tests, counted as `game signature` does
- statements covered and statements in all, from the cover profile
- `declared` counts tracked top-level Test and Fuzz declarations across build
  variants, excluding the TestMain harness and subtests.
- `packages-passed` counts packages with successful results, including
  cached and sealed results. It does not measure individual test execution.

then the totals, and the commit and tree the release was cut from.
`dirty` says whether the tree had changes; a release is always clean.

## format

    fingerprint 2
    commit 219a46...
    tree 7f3c0e...
    dirty false
    package cmd/game code 14465 tests 28685 statements 9120
        covered 9120 coverage 100.0 declared 1020 packages-passed 1
    package internal/count ...
    total code ... tests ... statements ... covered ...
        coverage ... declared ... packages-passed ... packages 24
    sha256 <64 hex>

    unhashed
    timing cmd/game 12.345s
    timing internal/count (cached)

each `package` and `total` line is one line in the file; the indented
second halves above are wrapped to fit this page.

packages are sorted by path. coverage is tenths of a percent, rounded
half up from the whole numbers. the `sha256` is of every byte above it,
up to and including the line before it.

`unhashed` and what follows hold
what varies from run to run (how long each package took, or that it came
from the cache) and are not part of the hash.

the same commit gives the
same hash; a changed line of code, a changed line of a test, a changed
count of covered statements, or a different commit changes it. the order
the packages are walked in does not.

a package with no tests has no statements in it: a run of only the
packages that need running does not list it, and the hash must not
depend on which run it was.

## sealed entries: what is not run again

each package with tests has one entry, `.game5/testing/fingerprints/
<import path>/entry.game`, in game's format (a name and its words a
line), with a `.gitignore` of `*` beside the first.

it holds the package, its test key and its coverage counts.

the key is `internal/keys`, game5-keys.md: the go version, the go test
words, the contents of every file the test binary links inside the tree,
embedded files, testdata, the variables asked for, rapid's count and the
build settings.

Older entries with two extra inferred counts remain readable.
Version 1 fingerprints still verify.

the seal is `internal/seal`, which is pzm's seal as doc/verbs.md of
puzzlemouth says it (declared there, not built): the file is hashed, and
the hash is the file's last line as a comment,
`# seal sha256:<hex>`, with ` session:<id>` after it for an agent's.

it says one of three things: sealed and unchanged, changed since it was
sealed, or not sealed.

signing with ssh-keygen is not done.

`game fingerprint` and `game release` take a package from its entry,
and do not run it, when the entry is sealed and unchanged, is filed at
the package's current key, and the key can see every edit (not a module
outside the tree).

anything else runs: no entry, a moved key, `--fresh`,
or a cover floor (which is judged on every package).

an entry that is
changed since it was sealed, not sealed, cut short, or not an entry is
said on stderr by package name, and the package runs and is sealed
again.

a package that ran and passed, and whose key did not move while
it ran, is sealed. an entry is written to a temporary name and renamed.

the packages that run go to one go test, with the words `game check
--cover` gives it. when every package runs, the package word is `./...`,
as check's is.

## order of work, and where it stops

1. these notes, then the types, then the function definitions
2. unit tests, anti-tests (a changed test line, a changed coverage
   count, a reordered walk, a changed timing must not change the hash
   the way it should not)
3. the functions and methods, lint, tests to full coverage of the new
   code
4. `game fingerprint` twice on game's own tree: the hashes must match;
   then check and release prepare on a small repository, the release's
   packages coming back `(cached)`
