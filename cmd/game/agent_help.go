package main

// agentBrief follows Puzzlemouth's generated verb and flag facts.
const agentBrief = `
game for agents

Game builds, tests and releases projects used by people and agents. Run
game --help or game VERB --help for syntax. The generated facts above are
descriptions, not a sandbox: tests, configured targets, runs and success
hooks can execute arbitrary project commands. Go tools and lanes use caches.

Configuration: personal settings normally live in ~/.config/game/config.
GAME_HOME changes the home used to find .config/game/config; set it to the
agent's own home when appropriate. The project supplies .game and may also
use .game5/, read after .game. game trees shows configured destinations.
In personal config, project NAME quiet omits exactly .game and .mutants
from releases and excludes those files from sweeps. It does not omit or
exclude .game5/; configure it separately if needed.

Road and dist: a road carries development branches and commits; a dist is
the destination for flattened releases. Either may be local or remote, and
neither name guarantees privacy or sanitation. Check which destination is
selected and follow the operator's instructions before pushing or publishing.
Game still calls the Git executable for several operations, including merge
and release.

Working: game check formats Go files in place, runs vet and tests, and can
write evidence. game test -- ARGS runs go test in the shared tests lane;
words after -- belong to the child. game lint applies configured rules;
--since REV, here and on game sweep, checks only files changed since REV.
game run NAME -- ARGS runs a configured command, which may have side effects.
game run --measure DIR NAME records elapsed and child CPU time, not GPU or
cost. Coordinate expensive work and do not assume lane facts limit other
processes on the machine.
game lane --priority QUEUE -- COMMAND requests a one-use queue jump with the
operator's SSH approval. Do not request it for an agent's own work unless the
operator explicitly asks; ordinary work joins without it. See doc/priority.md.

Branches: game ready fetches origin into a temporary repository and previews
unmerged origin branches independently against the current branch. Use game
ready RC to name another local branch; --all also shows local-only and
already-merged branches. A clean preview is not a guarantee after branches
move or other merges land. game
merge NAME merges a local branch, leaving conflicts for the operator. game
pull fast-forwards the current branch from the selected road; game push
sends it to that road. origin and the configured road may differ. When the
road branch diverged, game pull preview compares it with the local branch
without updating the checkout. The suggested game pull merge command pins
both commits; add --sign to sign a new merge commit. A conflict leaves Git's
merge in progress. After resolving and staging, use game merge --continue;
use game merge --continue --sign to sign it, or game merge --abort to stop.
game resolve PATH prepares a private candidate only; inspect and apply it
yourself, stage it, and finish the merge. It does not update the index.

Release: game release TAG checks and prepares a local release ref; it does
not publish. It constructs a release tree from committed HEAD, omitting
configured omit paths and TODO/REMAINING working lists. A configured license
replaces or adds LICENSE.txt in that tree. Normally it makes one new commit
with the dist's main as parent when present, without publishing the road's
individual commits. If dist's main already has that tree, it reuses main.
Preparation can install a pre-push hook, format files and write evidence.
Release preparation uses Go's package test cache. Use --fresh when tests
read inputs Go cannot track, such as services or files outside the module.

Game sweeps the release tree for configured never-words, the author's name,
setting values, and patterns such as session material, machine paths, UUIDs
and email addresses. Findings refuse the release; the sweep does not
silently rewrite them. It does not sweep road history or generally recognize
attribution; an author's name or email may match another check. Excluded
paths and allowed findings have configured exceptions, and the patterns
cannot prove that content is free of sensitive material. Review the content
before publishing. game release diff TAG compares committed HEAD with the
dist; it does not include uncommitted work.

game release push TAG --publish --dry-run previews a non-local push; the
real push sends the prepared commit and tag. --pr pushes a branch and tag
before opening a GitHub pull request, so a later error does not prove nothing
was published. Inspect remote refs and any PR before retrying an uncertain
push. A release does not merge the road RC to main or create the next RC.

Concurrent release work is not fully isolated. Game cannot yet bind a
reviewed prepared ref or an existing remote tag against replacement,
atomically verify refs Git skips as unchanged, or ensure checks saw a tree that
was restored. Game rejects multiple push URLs and differing resolved read
and push URLs, but Git configuration can change after that check. Coordinate
releases, keep Git configuration stable, and inspect the actual destination
and refs before and after a push.

Release commands refuse Git environment variables that redirect the
repository, worktree, index or object store, and most injected Git config.
New tags are made in a private repository. Custom signers must work there;
relative signer and SSH key paths are refused. Relative and empty PATH entries
resolve from the worktree root, or the invocation directory for a bare repo.
Windows drive-relative and root-relative PATH entries or source paths, and
quoted PATH, are refused.

More: doc/guide.md, doc/index.md, doc/maintainers.md and doc/resolve.md in
the source checkout explain the workflows and their limits.
`
