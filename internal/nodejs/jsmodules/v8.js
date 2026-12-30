// v8: what can be answered without a V8. kuhl runs on goja, so there is no
// snapshot and no serializer; those names are missing rather than pretended.
"use strict";

module.exports = {
  // Node answers 0, not false (v22.24.0, v24.18.1).
  startupSnapshot: { isBuildingSnapshot: function () { return 0; } },

  // The numbers are those of the Go heap the scripts live in.
  getHeapStatistics: function () {
    var used = process.memoryUsage(), limit = require("os").totalmem();
    return {
      total_heap_size: used.heapTotal,
      total_heap_size_executable: 0,
      total_physical_size: used.heapTotal,
      total_available_size: Math.max(0, limit - used.heapUsed),
      used_heap_size: used.heapUsed,
      heap_size_limit: limit,
      malloced_memory: 0,
      peak_malloced_memory: 0,
      does_zap_garbage: 0,
      number_of_native_contexts: 1,
      number_of_detached_contexts: 0,
      total_global_handles_size: 0,
      used_global_handles_size: 0,
      external_memory: used.external || 0
    };
  },

  // There are no V8 flags to set; node ignores most of them after the start too.
  setFlagsFromString: function () {}
};
