# Preparing a conflict candidate

After a merge stops with a text conflict, `game resolve PATH` opens one
conflicted file in a terminal. It shows a hunk at a time, with nearby
context and, when Git included it, the common base.

- `>` keeps the current branch's side of the selected hunk.
- `<` takes the incoming branch's side of the selected hunk.
- `n` and `p` move between hunks; the arrow keys scroll.
- `e` edits the candidate in the program named by `VISUAL`, or `EDITOR`
  when `VISUAL` is unset. The value must name a single executable; use a
  wrapper if the editor needs arguments. Edits stay in memory until saved.
- `s` saves a private candidate and prints its exact path. A candidate may
  still contain unresolved conflicts. `q` quits; if there are unsaved
  changes, press `q` again to discard them.

Game does not change the checkout or the index. The candidate reflects the
file as it was when the screen opened, so compare it with the current file and
inspect the entire candidate for remaining conflicts before applying it.

Apply it yourself, stage the result, and finish the merge using your normal
workflow: `game merge --continue`, or `game merge --continue --sign` to
sign the merge commit. Use `game merge --abort` to abandon it. Game does
not apply or stage the candidate.

If an editor or terminal failure occurs, Game reports where it kept any
recovery copy.

The resolver handles regular text files with the usual three index stages,
matching file modes and standard seven-character conflict markers. Binary,
add/delete, mode-changing, ambiguous and custom-marker conflicts are left
unresolved. It refuses to run without a terminal.

Game ships a colourway for this screen. Set `GAME_THEME` to the path of a
libtheme-css colourway to choose your own. Its `:root` must define `--ground`
and `--ink`; libtheme resolves the other semantic colours from these.
