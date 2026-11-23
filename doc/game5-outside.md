# where selected test verbs write

this is a focused test of selected 0.5 verbs with an empty home, cache, config
and temporary directory. it is not a promise that all Game commands read or
write only inside the project.

for example, lanes use the user cache, install writes its chosen directory,
and ready uses a temporary repository and fetches origin. this page says what
the test checks.

the code is `cmd/game/outside_test.go`. it makes a module of two
packages in a git repository with one commit. it runs game as a child
with the home, cache, config and temporary folders each empty.
go's own folders are elsewhere, and its telemetry is not counted.

the verbs run in order: status, check, status, check --stale, convert,
signature --write, reach --collect on one package, reach, status. each
must succeed.

then the four folders must be empty, but for what is allowed below.

.gitignore must be byte for byte what it was.

git status must show only
`.game5/` settings, `.game5/metrics/analysis.md` and the store under
`.game5/testing/`. a failure names each path and the verb after which
it first appeared.

## what it found

- `check` writes `game/lanes/tests/` in the user's cache folder
  (`cmd/game/lanes.go` laneFolder; `internal/lanes/ticket.go` keepTook
  writes `took/<hash>`; a `lane-1` lock file stays). `reach --collect`
  does the same on its own, since it holds the tests lane.
- `mutants` keeps its copies in `game/mutants` there. its test is
  skipped, naming the path.

## what is allowed

exactly `game/lanes/` in the cache folder, and the folders above it.
the lanes are one queue for the whole machine, so they cannot live in
one project. a file beside `lanes` still fails the test.

the lanes have their own test, skipped with the paths named: whether
they stay outside the project is the owner's call.

the fixture's go line is the version of the go on PATH, read at test
time with the toolchain held local. the test takes about 5 s, the
mutants one about 4 s.
