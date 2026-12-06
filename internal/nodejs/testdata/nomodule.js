try {
  require("child_process");
  console.log("loaded");
} catch (e) {
  console.log(e.code, /child_process/.test(e.message));
}
