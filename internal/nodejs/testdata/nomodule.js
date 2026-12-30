// child_process, worker_threads and v8 are loadable now, so this probe asks
// for a core module kuhl still does not have. The error must carry
// MODULE_NOT_FOUND and name the module.
try {
  require("repl");
  console.log("loaded");
} catch (e) {
  console.log(e.code, /repl/.test(e.message));
}
