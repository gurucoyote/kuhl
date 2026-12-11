// perf_hooks: the performance global under its module name, which is how most
// packages reach performance.now(). PerformanceObserver, monitorEventLoopDelay
// and createHistogram are not here: they would have to measure something, and
// an observer that never fires looks like a quiet program, not a missing one.
"use strict";

module.exports = { performance: globalThis.performance };
