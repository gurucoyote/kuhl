// child_process is no longer a good example of a missing module: kuhl has it.
// worker_threads is one kuhl does not have, and does not want.
try {
  require("worker_threads");
  console.log("loaded");
} catch (e) {
  console.log(e.code, /worker_threads/.test(e.message));
}
