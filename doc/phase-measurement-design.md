# phase timing for check, release and sweep

**Status: proposal.** The 0.5.5 RC implements timing for configured
commands through [game run --measure](run-measurement.md). Timing the
individual phases of check, release and sweep is proposed here for a
future version. This proposal has no assigned release milestone.

A measurement belongs to one Puzzlemouth invocation. Give the command an
optional recorder created from a `--measure DIR` flag, then pass the recorder
explicitly into the call chain. Do not use an environment-held global
recorder: game is called recursively and its tests run code in parallel.

Each invocation owns its own 0600 JSONL file and random ID.

Keep version, run_begin, phase_begin, phase_end, run_end and UTC timestamp;
phase_end includes monotonic elapsed wall seconds and succeeded/failed. A
phase identifier and parent identify nested spans, not an assumption that
child times can always be summed. Use fixed phase names only.

Do not record argv, paths, remote names, tags, error strings or environment. A
complete begin without end is interrupted/unknown, not zero or failed. The
recorder refuses startup if the opted-in output cannot be created; a later
write failure warns once and must not change the work's result.

Sync each event or document a batching policy and its loss window. No output
changes in the successful case: a user can find the file in DIR. Telemetry
errors may be said on stderr.

Add wrappers so existing internal callers and tests keep their signatures:

- `checkWith` delegates to `checkWithTrace(..., trace)`; its `coverAsk`
  carries the per-call trace to `checkInLane`. Time pre-build, lane selection,
  tests-lane wait, GPU-lane wait, gofmt, vet, test and coverage separately.

  Each wait begins after its queue decision, and ends when acquired or
  refused; mark inherited lanes distinctly with zero wait only if the
  measurement actually established inheritance. Do not label all of
  `suiteLanes` a wait: it runs two `go list` calls first.
- `releasePrepare` and `releaseStack` delegate to variants receiving a trace.
  Time the preflight gates, `releaseChecks`, lint, check (with the same
  trace), each named test target without recording its name, and harden.

  Wrap `release.Prepare` / `release.Stack` as coarse assembly spans first;
  then add an optional, no-op phase callback to the release options API to
  split tree construction, sweep, network and commit. The callback cannot hold
  an application lock while doing IO.
- Standalone sweep's `laned` wrapper starts the trace before lane acquisition
  and injects it into both the lane wait and `sweepVerb`. Time the tree sweep
  after acquisition. Inside release the sweep span must be emitted by
  internal/release, since release does not call the standalone sweep verb.
- Record completion via defer, including failures and cancellation. Do
  not manufacture an end event when killed. Return original errors and
  preserve exact stdout/stderr except for recorder failures.
- Tests use an in-memory collector and controlled clock. Verify nested spans
  and phase outcomes for success, refusal before execution, a lane held by a
  separate process, failed vet/test/sweep, and simulated record failure;
  verify --measure parsing and child output remain unchanged.

  Integration tests use isolated local fixtures, never a real release push,
  and run in the shared tests lane.

Keep CPU/GPU separate: these spans measure wall duration only. Existing
run observations report the OS's waited-child CPU, not a full subtree.
Device-wide GPU readings are not process attribution and must carry
availability and sample interval. Pricing waits for the user's rates.
