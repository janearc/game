# keys: what decides a package's test result

this is for whoever is asking why game ran a package's tests again, or
why it did not. the code is `internal/keys`.

## what a key is

a key hashes the inputs Game tracks for one package's test result. a result is
kept under its key and may be reused while the key is the same. the inputs are
not complete: read the limits below before relying on it.

a key that misses an input gives back a wrong answer, so each input below has
a test that changes it alone and expects the key to change.

`keys.For` makes the key of every package in the module that has tests.
it asks go (`go list -deps -test -json ./...`, `go env GOVERSION`
and `go env` of the build settings, input 10), and reads files
through the `fs.FS` it is given, never by absolute path.

`keys.Go()` asks the go on the path; `keys.Through(run)` asks go by the
runner given, as check runs go.

it runs nothing else, and the same tree gives the same key whatever
order go or the file system lists things in.

a key is a list of inputs, each a kind, a name and a digest (sha256,
hex), sorted by kind and then name, and `Sum`, the sha256 of the package
path and the list.

## the ten inputs

1. `GoVersion`: the output of `go env GOVERSION`.
2. `Flag`: the flags game gives go test, as words, in order.
3. `Rapid`: rapid's count of checks. present only when the text
   `pgregory.net/rapid` is in a test import of the package, so a
   `/v2` or a sub-package counts. `check` groups packages by the same
   text (`splitRapid`): the two rules must stay the same.
4. `Source`: the contents of every source file of the package: go, cgo,
   c, c++, objective-c, headers, assembly, fortran, swig, syso, and its
   test and external test go files. the name is the path in the repo.
5. `Source`: the contents of the source files of every package the test
   binary links whose directory is inside the tree, whatever its
   module: this one, `vendor/`, a workspace module, a replaced
   directory. the name is the path relative to the tree.

   their test files are not included: only the package under test
   has its tests linked.
6. `Embed`: files the package embeds (its own, its tests', its external
   tests') and the files its dependencies inside the tree embed.
7. `Testdata`: every file under the package's `testdata`, by path and
   contents.
8. `Module`: for each other module that is linked, its path and
   version, and the replacement if go reports one. when its files are
   not seen (outside the tree) and no version names them (a workspace
   module, a replace to a directory), the name ends in ` (unversioned)`.

   a go.mod or go.sum change that moves a linked version moves the
   key; one that moves nothing linked does not.
9. `Environ`: each environment variable the caller names, by name and
   value. unset and empty are different. with no reader given, the
   variables are read from this process.
10. `Build`: go's build settings, as `go env` reports them: `GOFLAGS`,
    `GOOS`, `GOARCH`, `CGO_ENABLED`, `GOEXPERIMENT` and the level of
    each architecture (`GOAMD64`, `GOARM64` and the rest). each is its
    own input by name, so `Moved` says which one changed.

    they decide which files are compiled and how: a build tag in
    `GOFLAGS`, or another `GOOS`, builds a different package from the
    same files. go uses the level of the `GOARCH` it builds for, and
    the others are empty lines here. all are asked of go in one call,
    and an answer that is not one line for each name is an error.

a kind's number is stored in the evidence files, so a new kind goes at
the end of the list and no kind changes its number.

## not inputs, on purpose

- file times. a touched file with the same bytes is the same file.
- the machine, the user, the working directory.
- the `_test.go` files of other packages, including the packages this
  one imports: they are not linked into this test binary.
- packages nothing links, and packages outside the list go gives.
- go files that build constraints exclude here (`IgnoredGoFiles`).
  a changed constraint is a change to a file that is keyed.
- the module's own go.mod and go.sum as files. their effect is the
  versions in input 8.
- files outside the tree, of a module replaced by a local directory or
  of a workspace module: see the limits.

## what moved prints

`key.Moved(old)` is the inputs of key that old lacks or has with a
different digest, and the inputs of old that key lacks, sorted. each is
printed as `kind name`, for example `Source internal/a/a.go` or
`Environ CI`. an empty list means the key is the same.

## limits

- the tree is the directory keys.For is given. a linked package
  outside it is not read by the source-file hasher.
- a `replace` to a directory outside the tree, or a workspace module
  outside it, is keyed by its path and replacement only. edit its
  files and the key does not move, and `status` cannot be trusted for
  a package that links it. the input is named `(unversioned)`.
- a linked directory is inside the tree when it is under the tree by
  any spelling of either: as given, or with its symbolic links
  resolved. a directory that cannot be resolved is taken as given.
- the go.mod `go` line is not keyed except through the go version.

## keys against go

the tests above change one input against a mocked go. the tests in
`internal/keys/real_test.go` change one input against go itself, and
compare. the test is `TestRealEachInputMovesTheKeysAndGo`.

each builds one small module in a temporary directory, with its own
`GOCACHE`: `a` imports `b`, `b` has a `testdata` file and an embedded
file, `c` links neither, `a`'s test reads one environment variable, and
`c`'s test imports a stand-in for rapid.

three outside modules are replaced by directories, so no network is
used: the stand-in for rapid and `dep` by directories inside the tree,
and `out` by one beside it.

the vendored and workspace rows change the fixture first: it is
vendored with `go mod vendor`, or made a workspace with a module
inside it and one beside it.

for each planted change, two things are checked on their own: which
packages' keys moved, and what `Moved` named; and which packages
`go test` ran again rather than printing `(cached)`.

the tests ask go as check does: the plain group with the words in the
key, and the rapid group apart with its count.

where the two sides differ, the test expects both answers, and the row
is in the table below. a row is a finding, not a fault in the test.

the ten inputs each agree with go in the plain case: a changed go
version, flag, rapid count, own source, linked source, embedded file,
testdata file read, linked module version, named variable and build
setting each turn the packages the doc says stale, and go runs them.

a file's time, a sibling nothing links, a dependency's test file, a
variable no one names or reads, go.mod text that moves no version, an
unchanged rapid count and a file a build tag leaves out, edited with
the tag off, move neither the keys nor go, except as the table says.

the cautious side is the one that runs a test again. a key that is too
fresh gives back a wrong answer; one that is too stale costs a run.

| change | the keys said | go said | cautious |
| --- | --- | --- | --- |
| a comment added at the end of a go file | that package's `Source` moved | cached | keys |
| a comment added that moves a line | that package's `Source` moved | ran again | both agree |
| a variable the test reads, not named to the keys | nothing moved | ran again | go |
| a variable named to the keys | `Environ` moved on every package | ran only the package that reads it | keys |
| a file edited in a directory a `replace` points to, inside the tree | `Source` of that file moved | ran the package that links it | both agree |
| the same, outside the tree | nothing moved; the module is named `(unversioned)` | ran the package that links it | go |
| a file of a package under `vendor/` | `Source vendor/...` moved on the packages that link it | ran them | both agree |
| a file of a workspace module inside the tree | `Source` of that file moved | ran the package that links it | both agree |
| a file of a workspace module outside the tree | nothing moved; the module is named `(unversioned)` | ran the package that links it | go |
| an embedded file of a linked package the test binary does not keep | `Embed` moved on it and the package linking it | ran the linker, cached the package itself | keys |
| a new file in `testdata` that nothing reads | `Testdata` moved | cached | keys |
| a testdata file touched, same bytes | nothing moved | ran its package again | go |
| `GOFLAGS=-tags=other` in the environment, no file uses the tag | `Build GOFLAGS` moved on every package | ran every package | both agree |
| the same, and a `//go:build other` file in package `a` | `Build GOFLAGS` moved on every package, and `Source` of the tagged file on `a` | ran every package | both agree |
| `CGO_ENABLED=0` | `Build CGO_ENABLED` moved on every package | ran every package | both agree |
| `GOEXPERIMENT=cgocheck2` | `Build GOEXPERIMENT` moved on every package | ran every package | both agree |
| the architecture level of this machine, `GOARM64` or `GOAMD64` | `Build` of that name moved on every package | ran every package | both agree |

notes on the rows.

- go keeps the time of each file a test opened, and does not give back
  a result when one is under two seconds old. the test gives every
  fixture file an old time for that reason. a testdata file touched
  with the same bytes still runs its package again.
- a variable named to the keys is part of every package's key, because
  the variables are common inputs. only the package that reads it can
  change its result.
- go keeps an embedded file out of the test binary when nothing the
  binary runs uses it. the keys do not look at that, and name it.
- go list runs with the same environment as the keys, so a build tag in
  the go flags setting changes which files it lists. the tagged file is
  then keyed as a `Source` of its package, besides the build setting
  that moved. a tag given to go test is in `Flag`, not in `Build`.
- go runs every package again when a build setting changes, even one
  whose files the setting does not touch, since the setting is part of
  how each is built. the keys do the same, and the table's rows say it.
- the go version case is not in the table because it agrees: a
  different go moves `GoVersion` on every package and go runs all of
  them. it needs a second toolchain in the module cache, and is
  skipped with a message when there is none.
- that case lowers the fixture's go line to the other toolchain's, as
  go will not run a module that asks for a newer go.
- input 8 sees the stand-ins for rapid and the outside modules as
  version `v1.0.0` replaced by a directory. a change of the required
  version moves `Module` on the packages that link it and go runs
  them. a directory inside the tree is keyed by its files too.
- go reports a vendored package with its directory in `vendor/`, the
  module path and version, the replacement, no `Main` and no module
  directory.
- a package of a workspace module has `Main` true, no version and the
  module directory. so the keys go by the package's directory, not by
  `Main`.
- go runs a package again only when its test binary changes. a
  constant the test never uses is folded away and go says cached, so
  the planted edits are to values the tests use.

## checks not run

`-race`, cgo and assembly files, a `go.sum` change, a module from the
module cache, `go work vendor`, external test files
and their embeds, and the real rapid are not run against go.

`GOOS` and `GOARCH` are asked of go and keyed, and tested against a go
that is given them, but no test runs the tests of another system or
architecture: a binary for another system does not run here.

## settings not seen

`Build` is the settings named above and nothing more. a setting go
reads that is not named there moves no key, and `check --stale` may
then give back a result go would run again.

none of these has been planted against go, so what each does is from
go's documentation, not from a test:

- `-race`, `-msan` and `-asan` given to go build. `-race` given to go
  test is in `Flag`, as every flag game gives.
- `CGO_CFLAGS`, `CGO_CXXFLAGS`, `CGO_LDFLAGS`, `CC`, `CXX` and the
  other settings of the C toolchain. they decide a package that uses
  cgo, and no other.
- `GODEBUG` and `GOGC`, as far as a test reads them: a variable a test
  reads is `Environ`, if the caller names it.
- `GOTOOLCHAIN` is seen through the go version it selects.

`GOEXPERIMENT` and the architecture levels were on this list until
the real-go test planted them: go ran every package again and the keys
did not move. they are in `Build` now.
