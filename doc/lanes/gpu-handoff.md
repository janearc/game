# GPU lane handoff

`game gpu-handoff -- GUARDIAN [ARGS...]` joins Game's GPU queue as a new
seat and transfers that seat to a trusted guardian. It refuses a GPU lane
inherited through `GAME_LANES`. Ordinary `game lane` behavior is unchanged.

The guardian runs in a new session with `/dev/null` as standard input,
output and error and must arrange its own logging. It receives no
`GAME_LANES` pathname mark.

The guardian receives `GAME_GPU_HANDOFF=1` and three inherited file
descriptors: 3 is the locked ticket, 4 the locked GPU lane, and 5 a pipe
for readiness. These are the original locked open file descriptions, not
new opens of their paths.

After accepting and retaining both descriptors,
the trusted guardian writes exactly `R` to descriptor 5 and closes it. The
readiness descriptor must not leak into render descendants.

It must retain
both lock descriptors, and pass both across every exec boundary for any
process that may continue to use the GPU. Descriptor numbers for those
children belong to the guardian's own protocol.

A successful exit says only that the guardian acknowledged the handles;
it does not say that rendering began, finished, or succeeded. Game closes
its copies after the acknowledgement without unlinking the ticket.

Game's
normal stale-ticket cleanup removes that ticket after its last holder dies.
The guardian must eventually drain and yield to other waiting Game jobs;
a continuous queue must not monopolize one seat indefinitely.

If the guardian was started but readiness fails, is malformed or times out,
Game reports an uncertain handoff and never kills the guardian or unlinks a
potentially live ticket. Do not automatically retry: the guardian or its
children may still be running.

A guardian must reconcile its own durable
attempts and coordinate any recovery. If Game itself dies after start, its
copies close; a recipient that still holds both descriptors keeps the lane.

This does not protect children that close the descriptors or ordinary Game
jobs whose parent dies without transferring them. The protocol is for
cooperating local launchers, not an authentication boundary.

Game waits up to 30 seconds for readiness. Its queue ordering is its existing
timestamp-based ordering, including its behavior across clock changes.

An optional `--forward-fd N` before `--` adds a caller-supplied regular-file
descriptor to the guardian as FD 6 and changes `GAME_GPU_HANDOFF` to `2`.
FDs 3, 4 and 5 retain their version 1 meanings.

The caller passes N to Game
through its own exec and must name a descriptor at least 3. Game duplicates
the same open file description; it does not reopen a path.

The caller and
guardian are trusted to ensure it is the intended locked file. An open
descriptor or matching pathname does not authenticate lock ownership.

The
guardian must retain and forward FD 6 to every surviving worker that needs
the capability, and close unintended copies. Omit the flag for version 1.

Game marks the source descriptor close-on-exec before starting the guardian;
the caller is responsible for how it was inherited by Game at startup.

`game gpu-waiters` emits version 1 JSON with `state` set to `none`,
`waiting` or `unknown`, a UTC `observed_at` completion time and the queue
path. A known count appears as `count`.

The query does not join the queue or
delete stale tickets. An unreadable, changed or ambiguous entry yields
`unknown`; callers must stop admissions and drain for `unknown` as well as
`waiting`.

The guardian can invoke it without `GAME_LANES`; the inherited `HOME` must
identify the same cache as the handoff. It must also treat invocation or JSON
errors as unknown.
Set an invocation deadline and treat a timeout as unknown too.

The status is a best-effort sequential scan, not an atomic snapshot. A
ticket can arrive or change during the scan or after a `none` result,
including between a check and dispatch.

Poll at a documented interval and
recheck before admission. When a waiter appears, stop admitting work,
let in-flight work finish, release both Game descriptors and rejoin Game's
queue.

Response time depends on successful polling and scheduling, plus the
time required to drain non-preemptible work; there is no atomic admission
guarantee.
