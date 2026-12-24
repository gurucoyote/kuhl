// Which core modules answer in this build? Prints one line per name so the
// answer to "what is missing" comes from the binary, not from the README.
var names = [
  "assert", "assert/strict", "buffer", "console", "crypto", "events", "fs", "fs/promises",
  "http", "https", "net", "os", "path", "path/posix", "path/win32", "process", "punycode", "querystring",
  "diagnostics_channel",
  "readline", "readline/promises", "stream", "stream/consumers", "stream/web", "string_decoder", "timers", "timers/promises", "tls", "tty", "url", "util",
  "util/types", "zlib", "child_process", "dgram", "dns", "dns/promises", "module", "perf_hooks",
  "async_hooks", "constants", "http2", "node:sqlite",
  "worker_threads", "vm", "v8", "os/constants"
];
var present = [], missing = [];
names.forEach(function (n) {
  try { require(n); present.push(n); } catch (e) { missing.push(n); }
});
console.log("vorhanden:", present.join(","));
console.log("fehlt:", missing.join(","));
