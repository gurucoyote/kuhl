// v8: what libraries ask at load time, without a V8 behind kuhl.
//
// kuhl runs on goja, which is not V8: there are no V8 heap and snapshot APIs
// to call. The names that libraries reach for while loading their module graph
// exist (vite 5 and import-meta-resolve call startupSnapshot.isBuildingSnapshot);
// anything that would need a real V8 says so instead of pretending.
"use strict";

module.exports = {
  startupSnapshot: {
    isBuildingSnapshot: function () {
      // Node answers 0 here (measured on v22.24.0 and v24.18.1), not false:
      // the number is the V8 C++ boolean.
      return 0;
    },
    prepareStackTrace: function () {
      return false;
    },
  },
};
