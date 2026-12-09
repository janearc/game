# Training queue

`game train submit [--model NAME] [--manifest PATH]
[--artifacts PATH] -- CMD [ARGS...]`
records the argument boundaries, working directory and selected environment,
then starts a detached worker if needed. Both paths must be absolute.

Jobs are ordered by a sequence
assigned under a queue lock. The worker stays available for later jobs.
It takes a single training lane and then the shared Game GPU lane for
each job, releasing both before the next.

`game train status` lists receipts and log paths; `game train --json status`
provides a machine-readable form without the saved environment. Records
and per-job logs live under `~/.local/share/game/training`, privately.

The submitted environment includes `HOME`, `USER`, `LOGNAME`, `PATH`,
`TMPDIR`, `VIRTUAL_ENV`, `PYTHONPATH`, `LANG`, `KEEL_SID`,
`CODEX_THREAD_ID`, and `SLAYER_` and `MLX_` settings. Other variables,
including credentials, are not recorded.

A failed command is recorded and the worker continues. If a worker dies
during admission or execution, the next worker marks the job interrupted
and stops the queue. It never automatically replays the job.

Inspect the
record, the process and all descendants before running
`game train resolve --stopped ID`; then `game train retry ID` queues it
again if desired.

Resolution does not signal processes and does not remove
logs or artifacts. A process still observed by PID is refused.

This is cooperative GPU admission: processes that do not use Game's GPU
lane are not excluded by it. The worker owns the GPU lane itself: if the
worker dies while its child survives, the lane can be released while that
child is still using the GPU.

The interrupted queue prevents another
training job from starting, but it cannot prevent unrelated Game GPU jobs
from starting. Do not rely on this queue for unattended crash-safe GPU
exclusion until the child has a separate lane guardian.

Job commands or their adapters remain
responsible for publishing live MLX progress; the queue does not invent
step counts or write the shared Barkeep progress file.

`GAME_TRAINING_DIR` may name an absolute alternative queue directory,
for example for an isolated integration check. The worker writes a PID
file there, but that file alone is not evidence of liveness: status
checks the worker lock.
