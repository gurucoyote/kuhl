// child_process and worker_threads are no good examples of a missing module
// any more: kuhl has both. v8 is one kuhl does not have.
try {
  require("v8");
  console.log("loaded");
} catch (e) {
  console.log(e.code, /v8/.test(e.message));
}
