# reach: which tests a change reaches

this is for whoever wants to know which of a stale package's tests a
change needs, and what they cost. the code is `internal/reach` and
`cmd/game/reach.go`. it advises. it does not change what `check` runs,
and a release still runs everything.

## `game reach --collect PACKAGE`

collects the evidence for one package, holding the tests lane. it is
expensive: every test of the package runs alone. it says the package's
last filed cost before it starts, and what the collection cost when it
ends.

1. builds the test binary once, under `bin/.reach`, with coverage of
   the whole module: `go test -c -cover -coverpkg=./...`, with the
   rapid count and link flag check uses.
2. lists its tests (`-test.list`). benchmarks, fuzz targets and
   examples are left out, and the line at the end counts them. their
   names are kept in the coverage evidence, in `Left`.
3. runs each test alone, `--workers` at once (4 unless given), each
   with its own cover profile and cover folder, `GOCOVERDIR` set to
   it, and a timeout of ten minutes. the seconds are wall seconds.
4. turns each profile's covered blocks into the functions they are in.
   a method is `Type.Method`; a function literal belongs to the
   function it is written in. a function is named `dir/file.go:Name`.
5. keys the package again, as `check` does after its tests. if its
   key moved, nothing is filed, and the line says "reach: not filed:
   P changed while it was collected". the hashes were read before
   the build; coverage of other bytes is not evidence.
6. files two records under the package's test key from `internal/keys`
   (as results are filed), and removes `bin/.reach`.

a test is run with the go the build ran under first on `PATH`, and its
`GOROOT`, from `go env GOROOT`. without an answer from go, a test gets
neither.

why: a module may ask for a newer go than the one on `PATH`. go then
runs the newer from the module cache, and puts it first on `PATH` for
what it starts. a test binary run on its own has no such `PATH`.

a go such a test starts is then the older one, which fetches the newer
into the test's empty `HOME`: about a minute, and read-only files its
cleanup cannot remove.

a child a test starts from its own binary, keeping the environment,
writes its coverage to the same folder, and it counts as the test's.

`.game5/testing/coverage/<import path>/<sum>.json`: when, the wall
seconds of the collection, the tests left out, every function a profile
had a block in (measured or not), and for each test its seconds,
whether it passed, its file, and the functions it reached.

`.game5/testing/ast/<import path>/<sum>.json`: the key with its inputs,
and hashes of the source the test binary links:

- each function of the module's linked packages, its test files left
  out: the tokens of its text, comments dropped, so a comment or a
  reformat is not a change. `//go:` directives are kept.
- each such file outside its functions: package clause, imports, types,
  variables, constants, and every `init` and `_` function.
- each test file of the package whole, and each outside its `Test`
  functions: helpers, variables, `TestMain`.
- which file each `Test` function is in.

a test that fails alone, times out, or has a profile that cannot be
read, is filed as reaching everything: unknown is never "reaches
nothing". a covered block in a file that was not hashed does the same.

both folders get the `.gitignore` the store writes. every file is read
and written through an `os.Root` on the repository.

## `game reach [PACKAGE...]`

runs no test. with no package named, it answers for every stale package
that has evidence, and counts the stale ones that have none.

for each package it takes the newest evidence (by when it was
collected), hashes the source as it is now, and compares.

**everything is reached**, and the reasons are said, when any of these
moved since the evidence:

- a key input that is not a go source file: the go version, the flags,
  rapid's count, a module version, an embedded file, testdata, a
  variable, a non-go source file. a go file added or removed counts.
- a file's outside-of-functions hash.
- a test file's outside-of-tests hash: a helper, a variable, `TestMain`.
- a new function, outside the test files. no test has been seen to
  reach it, and it may be called from anywhere.
- a changed or removed function that no profile had a block in.
- a changed or removed function that was measured and that no collected
  test reached. the collection runs no example or fuzz seed, which
  `go test` does, so one may cover it. the reason names the function.

otherwise a test is **reached** when it reached a changed or removed
function, when its test file changed, when it is new since the
evidence, or when it was filed as reaching everything and anything
changed. nothing changed reaches nothing.

`go test` runs examples and fuzz seed corpora, and the collection did
not, so none is known to be unreached. whenever any test is reached,
every example and every fuzz target the collection left out is reached
too, by name.

the count says so on its own line, "and 2 examples and fuzz targets
that were not measured, cost not known", and the `-run` pattern holds
their names. benchmarks are not run by `go test` without `-bench`, and
stay out. nothing reached reaches no example.

    cmd/game  evidence of 2026-11-13 14:02 UTC, advice
      1 of 559 tests reached, 0.4 s of 476 s
      and 2 examples and fuzz targets that were not measured, cost not known
      changed: cmd/game/status.go:status
      -run '^(TestStatus|ExampleStatus|FuzzStatus)$'

the last line is the `-run` pattern, "run the package whole" when
every test is reached, or "nothing to run". from 1000 characters the
pattern is not printed, and the line says so.

the time on the first line is when the evidence was collected, in UTC.
a package with no evidence says how to collect it, and counts as
everything reached.

## what it cannot see

- a test that reads a file at run time, outside testdata and embeds.
- a goroutine a test leaves running: what it runs after the test's
  process exits is not in the profile.
- code that is not instrumented: test files of other packages, other
  modules, a program the test builds and runs, and a child of the
  test binary started with an environment that drops `GOCOVERDIR`.
- order between tests. each test is measured alone.
- examples and fuzz targets are not measured, so the answer holds
  all of them whenever it holds any test. one added since the
  collection is not in the evidence, and not in the pattern: run
  the package whole when a test file gained one.
- a function moved between files reads as removed and new, which is
  everything: conservative, not wrong.
