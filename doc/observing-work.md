# Observing live work

`game observe PID --seconds 3 --out /absolute/path/sample.txt` takes a
bounded macOS stack sample of an already-running process. The report is
private (mode 0600), and an existing output file is never replaced. The
command does not change the target's scheduling or cancel it.

A stack sample shows where threads were observed. A repeated stack is not
proof of an unproductive spin: correlate it with work completed and a
timeline before drawing a conclusion.

Apple's
[sampling guide](https://developer.apple.com/library/archive/documentation/Performance/Conceptual/CodeSpeed/Articles/DiagnosingSlowness.html)
describes this limit.

For a short CPU/GPU timeline, macOS Instruments offers the Metal System
Trace template. Its hardware counter availability depends on the machine
and recording settings; profiling changes the observed workload.

See
[Apple's Metal profiling guide](https://developer.apple.com/documentation/xcode/analyzing-the-performance-of-your-metal-app)
and [MLX Metal debugging](https://ml-explore.github.io/mlx/build/html/dev/metal_debugger.html).

GPU busy, allocator cache, hardware cache misses, memory bandwidth and swap
traffic are different observations; none alone proves a coherence problem.
