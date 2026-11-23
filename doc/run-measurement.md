# measuring a run

`game run --measure DIR NAME -- ARGS...` keeps a small record while it runs
the steps named in the project. DIR is created if it is missing. The flag can
also follow NAME; after `--`, it belongs to the application.

Each invocation gets its own `game-run-*.jsonl` file there with permissions no
broader than owner-only. Game says its path on stderr. Without `--measure`, no
record is made. The child still owns the terminal and its exit status still
decides whether the next step runs.

Each JSON line has a version, an event and a UTC timestamp. `run_begin` names
the configured run; `step_begin` names the one-based step number.

`step_end` has the elapsed wall seconds, outcome and, when a child was
started, its exit code and the user and system CPU seconds the operating
system reported when Game waited for that child. `run_end` gives the run's
outcome. A child killed by a signal can have exit code -1.

A child that could not start has no CPU or exit-code fields. The evidence does
not include the program, its arguments, environment or output.

These CPU numbers describe the waited-for child as the operating system
reports it. Depending on the operating system and what that child reaped, they
may include some descendant work; they are not a complete process-tree
account. A background or detached process may outlive the step.

There is no GPU measurement, memory sampling, device utilization, power or
price in this record. In particular, a missing number is not zero.

Game flushes each event and asks the filesystem to retain it. If the
measurement file cannot be started, the run does not start. If a later write
fails, Game warns once and lets the work continue.

A crash, a kill, a full filesystem or a machine failure can leave a partial
file or lose recent evidence: a `step_begin` without `step_end` is not proof
that the child stopped, and a missing `run_end` is not a success or failure.

Each record stands alone so a partial final line can be recognized and
ignored.
