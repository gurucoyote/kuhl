// The questions packages ask before they pick a native binding or a limit.
const v8 = require('v8'), { header, sharedObjects } = process.report.getReport();
console.log(v8.startupSnapshot.isBuildingSnapshot());
const heap = v8.getHeapStatistics();
console.log(Object.keys(heap).join(), heap.used_heap_size > 0, heap.heap_size_limit > heap.used_heap_size);
console.log(header.glibcVersionRuntime, header.arch === process.arch, header.platform === process.platform, header.nodejsVersion === process.version);
console.log(header.cwd === process.cwd(), header.processId === process.pid, Array.isArray(sharedObjects));
