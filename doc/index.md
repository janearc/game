# game documentation

new to game? start with [the guide](guide.md). it walks from a fresh build
to a release candidate, a release and a measured run. the rest of the
shelf is here when you want more detail.

## using game

- [getting started](getting-started.md): personal and project config,
  hooks, pairing, daily commands and a first release.
- [game for maintainers](maintainers.md): road and dist, stacks,
  release gates and recovery.
- [operation](../operation.md): never-words, build stamps, mutation
  isolation and the shared machine lanes.
- [GPU lane handoff](lanes/gpu-handoff.md): protocol for a trusted
  guardian to retain a GPU seat.
- [resolving a conflict](resolve.md): prepare a candidate in the terminal.
- [measuring a run](run-measurement.md): per-step timing and CPU evidence.
- [training queue](training-queue.md), [priority admission](priority.md)
  and [observing a process](observing-work.md).
- [hardening](hardening.md): source and module checks, Mach-O PIE checks
  and macOS leak checks, with their limits.

## game 0.5 reference

- [`.game5/` layout](game5-directory.md) and
  [converting `.game`](game5-convert.md).
- [test status and stale checks](game5-status.md),
  [test keys](game5-keys.md) and [evidence storage](game5-evidence.md).
- [release fingerprints](game5-fingerprint.md).
- [test reach](game5-reach.md) and [repository signature](game5-signature.md).
- [mutation runs](game5-mutants.md), [sample scores](game5-sample.md)
  and [stored mutation scores](game5-mscore.md).
- [where selected verbs write](game5-outside.md): the scope of a test,
  not a general filesystem confinement guarantee.
- [never-words internals](../internal/sweep/never/README.md).

## Using project settings from Go

Import `github.com/janearc/game/gameconfig` and call
`ProjectSettings(configHome, home, project)` to read builder settings.
Project values override global values. The result is a map and an error.

## records and plans

- [measurements from 13 November](game5-measurements.md) are a historical
  benchmark, not a promise of current timings.
- [phase timing design](phase-measurement-design.md) is a proposal, not
  an implemented `check` or `release` measurement interface.
- [changelog](../CHANGELOG.md) records changes over time.

The reference pages are written for the development tree. `game --help`
and `game VERB --help` describe the binary you are running; `game --age`
helps identify it. `game --agent-help` and `game --help-claude` print the
same self-contained briefing for agents.
