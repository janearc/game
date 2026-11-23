# game convert

`game convert` writes a `.game5/` that says what the repository's `.game`
says. it is for the day you move a repository to the directory layout
described in `game5-directory.md`.

it reads `.game` and writes only under `.game5/`. it does not touch
`.game`, your game config, or anything else.

## what to run

    game convert --dry-run     say each file it would write; write none
    game convert               write .game5/, then compare

when `.game5/` already contains settings, convert writes nothing and exits
non-zero. compare the settings by hand before changing them. an empty
`.game5/`, or one containing only `testing/` and `metrics/` evidence, does not
by itself prevent conversion.

do not remove those evidence directories to retry; preserve or back up their
contents before making changes.

convert ends by reading `.game` and `.game5/` each on its own, as
game does, and saying whether they give the same configuration. if they
do not it says what differs, leaves what it wrote in place, and exits
non-zero. the `game` line is the one difference it expects (below).

when they agree, remove `.game` yourself. convert never does.

## what it writes

each list key goes in its folder (`config.FolderFor`), without the words
the path now says. keys said once, and any key with no folder, go in
`project.game` as whole lines.

    stack lines          stack/members.game
    lint rules           lint/rules.game
    lint allow lines     lint/allow.game
    target NAME ...      targets/NAME.game
    run NAME ...         runs/NAME.game
    hook VERB ...        hooks/VERB.game
    needs NAME ...       needs/NAME.game
    wants NAME ...       wants/NAME.game
    var                  vars/vars.game
    omit                 omissions/paths.game
    exclude              excludes/paths.game
    patches              patches/dirs.game
    cover allow          cover/allow.game
    other cover lines    cover/floor.game
    gpu                  gpu/packages.game
    sweep                sweep/allow.game

a name that is not plain (letters, digits, dot, dash, underscore) is
lowercased and the rest dropped.

lines of one key come out in the order `.game` had them. files are read
in byte order, so when grouping by name would change that order (target
a, target b, target a again), the key's files are numbered instead:
`01-a.game`, `02-b.game`, `03-a.game`.

a line whose first word after the key repeats the key (`target target`)
would be cut by the reader. when any line of a key does that, all of that
key's lines go whole into `.game5/KEY.game`.

## comments

a `#` comment goes with the first setting after it, into that setting's
file; a blank line between does not separate them. comments before the
first setting are the file header and go to the top of `project.game`.
comments after the last setting go to the end of `project.game`.

## the game line

a `game` line is not written: `.game5/` being there says the repository
is game5's, and the reader would warn and skip it. convert says on
standard output that it dropped the line and what it said.

so the two configurations differ in the least game wanted; the
comparison leaves that out.

## what it does not carry

`$name`, `$author`, `$license` and `$words` reach only the file that says
them. `var` lines reach every file. a line that used `$name` in `.game`
will fail to read in its new file; the comparison says so. use a `var`.

## for code

`config.Convert` makes the plan, `Conversion.Write` writes it,
`Conversion.Verify` and `config.Compare` read both and say what differs
(`config.Differences` compares two configs).

a dry run does not compare, since nothing is written to read back. the
verb is `convertVerb` in `cmd/game/convert.go`.
