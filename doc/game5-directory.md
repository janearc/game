# the .game5 directory

game 0.5.0 reads a repository's settings from a directory, `.game5/`,
as well as from `.game`. each file in it is about one thing, and the
folders it sits in say what that thing is. `.game` keeps working, and a
repository with no `.game5/` reads exactly as it did.

## the layout

    .game5/
      project.game          whole lines: name, license, rapid checks N
      lint/
        width.game          width 80
        abbreviations/
          esa.game          ESA NOAA
      omissions/
        docs.game           doc/drafts
      targets/
        demos.game          demo . :: go run ./cmd/demo
      vars/
        tools.game          TOOLS ~/tools
      testing/              not configuration; never read
      metrics/              not configuration; never read

## how a line is read

the folders between `.game5/` and a file go in front of each of its
lines, and the result is read as a `.game` line: `ESA NOAA` in
`lint/abbreviations/esa.game` is `lint abbreviations ESA NOAA`.

the file's own name is for people; game does not read it.

the first folder is a key, or the plural people say for it. every
folder after it is a word, as it is written.

    folder              key
    lint                lint
    omissions, omit     omit
    targets, target     target
    runs, run           run
    excludes, exclude   exclude
    vars, var           var
    hooks, hook         hook
    needs               needs
    wants               wants
    patches             patches
    stack               stack
    includes, include   include
    cover               cover
    gpu                 gpu
    sweep               sweep

a `.game` file directly in `.game5/` gets no words: its lines are whole
lines, key first, for what is said once (`name`, `license`, `author`,
`rapid checks N`, `gomaxprocs N`, `timeout 30m`). blank lines and `#`
comments are skipped everywhere; line numbers are the file's own.

## the order

files are read in byte order of their path under `.game5/`, except that
everything under `vars/` is read first, so every other file may use
`$NAME`.

a vars file may use the vars of those before it, and a var a file
defines itself stands in that file. `$name` and the other settings
reach only the file that says them.

a list key, such as lint or omit, gathers the lines of every file. a
key said once, said in two files, keeps the later file's value.

`.game` is read before `.game5/`. where both say a thing, `.game5/`
stands. lint rules in either replace the lint rules in your game config,
as a lint rule in `.game` always has.

## warnings

nothing in `.game5/` is refused for being in the wrong place. game says
what it found and what it did, on stderr, once, before the verb runs.
each warning names the file, and the line when there is one:

    game: warning: R/.game5/lint/abbreviations/esa.game:2: the line
      says "lint abbreviations" again, which its path says; read as
      "ESA"
    game: warning: R/.game5/scratch: no key is named scratch; the
      folder is not read
    game: warning: R/.game5/lint/notes.txt: not a .game file; not read
    game: warning: R/.game5/lint/width.game: the file is empty;
      nothing read
    game: warning: R/.game5/project.game:3: game is not said in
      .game5, whose being here says the repository is game5's; the
      line is not read
    game: warning: R/.game5/b.game:1: name is said in R/.game5/a.game
      too; the later, R/.game5/b.game, stands
    game: warning: R/.game: this repository has .game and .game5;
      .game is read first and .game5 stands where both say a thing
    game: warning: R/.game5/lint/link.game: not a plain file; not
      read
    game: warning: R/.game5: not a directory; not read

R is the repository's directory. a symbolic link is not read, so
nothing outside the repository is ever reached through `.game5/`.

a line that is wrong in itself is still an error, as it is in `.game`:
a bad value, or an unknown key in a top-level file. the error names the
file and line, and the verb does not run.

## what is not read

- `testing/` and `metrics/`, at the top of `.game5/`: they hold test
  results and analysis, not settings.
- a `game` line: the directory says the repository is game5's.
- a folder at the top whose name is not in the table above.
- a file whose name does not end `.game`, a symbolic link, and an empty
  file.

## for code

`config.Load` reads `.game5/` on its own. `cfg.Warnings()` is what it
warned about. `config.KeyFor(folder)` and `config.FolderFor(key)` are
the table above, for a tool that writes a `.game5/`.
