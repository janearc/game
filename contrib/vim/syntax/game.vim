" vim syntax for game's settings: ~/.config/game/config and a repository's
" .game. copy syntax/, ftdetect/ and ftplugin/ into ~/.vim or ~/.config/nvim.
" the colours come from your colourscheme; nothing here picks one.

if exists("b:current_syntax")
  finish
endif

" game refuses a word it does not know at the start of a line, so vim
" marks one red first. everything below that knows the word wins.
syn match gameUnknown "^\s*\S\+"

syn match gameKey "^\(author\|words\|name\|exclude\|omit\|sweep\|lint\|target\|run\|needs\|wants\|set\|stack\|include\|patches\|license\|rapid\|cover\|game\|gpu\|var\|hook\|gomaxprocs\|timeout\|lane\)\>"
syn match gameProject "^project\>" nextgroup=gameProjectName skipwhite
syn match gameProjectName "\S\+" contained
syn match gameBlockKey "^\s\+\(road\|set\)\>"
" dist is the remote that publishes, so it stands out.
syn match gameDist "^\s\+dist\>"
" default marks the road or dist a verb uses when it is not told which.
" the words after a key look behind to it, because the key's own match
" has taken the start of the line by then.
syn match gameDefault "\(^\s\+\(road\|dist\)\s\+\)\@<=default\>"
" default with nothing after it is refused: it wants the path it marks.
syn match gameDefaultBare "\(^\s\+\(road\|dist\)\s\+\)\@<=default\s*$"

syn match gameLintRule "^lint\s\+\zs\(width\|tab\|rows\|paragraph\|comments\|print\|exclaim\|shout\|abbreviations\|words\|chain\|commas\|opener\|history\|harden\|allow\|skip\)\>"
syn match gameSweepKind "\<\(paths\|sessions\|uuids\|emails\|word\)\>"
syn match gameName "\(^\s*\(set\|needs\|wants\|stack\|include\|var\|hook\)\s\+\)\@<=\S\+"
syn match gameNumber "\s\zs\d\+\>"
" game 0.5.0 and the like: the version a file needs; game takes a v
" before it too.
syn match gameVersion "\s\zsv\?\d\+\.\d\+\.\d\+\>"
syn match gameDelimiter "\s\zs::\ze\s"

" a $ that starts no var is refused, so vim marks one red first; $NAME,
" ${NAME} and $$ (a dollar) are defined after it, and win where they
" match. a name starts with a letter.
syn match gameBadDollar "\$"
syn match gameVarRef "\$\a\w*\|\${\a\w*}"
syn match gameDollar "\$\$"
syn cluster gameDollars contains=gameBadDollar,gameVarRef,gameDollar

syn match gamePath "\~\?/\S*" contains=@gameDollars
syn match gameURL "\<\(https\?\|ssh\|git\)://\S\+\|\<git@\S\+"
      \ contains=@gameDollars

syn match gameComment "^\s*#.*$" contains=@Spell

hi def link gameUnknown     Error
hi def link gameKey         Keyword
hi def link gameProject     Keyword
hi def link gameProjectName Title
hi def link gameBlockKey    Statement
hi def link gameDist        WarningMsg
hi def link gameDefault     Special
hi def link gameDefaultBare Error
hi def link gameLintRule    Function
hi def link gameSweepKind   Constant
hi def link gameName        Identifier
hi def link gameNumber      Number
hi def link gameVersion     Number
hi def link gameDelimiter   Delimiter
hi def link gameBadDollar   Error
hi def link gameVarRef      PreProc
hi def link gameDollar      Special
hi def link gamePath        String
hi def link gameURL         Underlined
hi def link gameComment     Comment

let b:current_syntax = "game"
