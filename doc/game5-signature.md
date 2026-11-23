# signature: the weight of a repository

this is for whoever wants to know where a repository's lines are, and
where its tests are thin. the code is `internal/signature` (counting and
rendering, no printing, no clock) and `cmd/game/signature.go` (the verb).

## game signature

    game signature            print the table
    game signature --write    print it, and write .game5/metrics/analysis.md

`game signature` takes no words. without `--write` it writes nothing.
with it, it writes one file, `.game5/metrics/analysis.md`, through an
`os.Root` on the repository, and nowhere else. nothing is read or
written outside the repository.

## what is counted

the files git tracks, from `git ls-files -z` through the repository's
`Runner`. untracked and ignored files are not counted. a tracked file
that is gone from the disk, or is not a plain file (a symlink, a
submodule), is skipped.

each file gets a language by its ending:

- `go`: `.go`, except `_test.go`, which is `go test`
- `markdown`: `.md`
- `shell`: `.sh`, `.bash`, `.zsh`
- `c`: `.c` and `.h`
- `yaml`: `.yaml`, `.yml`; `toml`: `.toml`; `json`: `.json`
- `game`: a file named `.game`, or ending `.game`
- `other`: anything else

lines are newlines, plus one when the file ends without one. an empty
file has none. a file with a NUL byte in its first 8000 bytes (the test
git uses) is binary: it counts as a file, and has no lines.

lines are added up by directory, the directory being the path's folder,
`.` for the top. for go that is the package.

the analysis file itself is not counted, and does not make the tree
dirty, so a second run at the same commit gives the same bytes.

## go against go tests

for each directory with go or go test lines, the ratio is test lines
over go lines. the histogram counts directories in five bands:

    fewer          under 0.8
    about as many  0.8 up to 1.5
    twice          1.5 up to 3.5
    five times     3.5 up to 7
    more           7 and over, and tests with no go beside them

a directory with go and no tests is in "fewer", with ratio 0.0. a
directory with tests and no go shows its ratio as "-".

## what it prints

a table a directory (go, test, ratio, other lines, files), where other
is every line that is not go; a table by language (files, lines) for
the whole repository; the histogram as bars, one mark a package, scaled
to 40 marks when there are more; and the totals.

the totals are lines of go, of go test, of everything; files; packages.
names longer than the column push it wider than 80; nothing is cut.

`--dry-run` says "would run game signature" and counts nothing, as for
any verb that may write.

the markdown file says the same, under a first line:

    written by `game signature` and committed. taken at 1a2b3c4-dirty.

the hash is short; `-dirty` follows when tracked files differ from
the commit or there are untracked files, not counting the analysis
file. a repository with no commit says `no-commit`.

## when it goes wrong

- not a git repository, or git fails: the error is git's, and nothing
  is written.
- a file that cannot be read: the error names it, and nothing is
  written.
- `--write` where `.game5/metrics` cannot be made: the table is printed
  first, then the error.
