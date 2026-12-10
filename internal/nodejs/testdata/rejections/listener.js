// process.on("unhandledRejection") takes it; node keeps running.
process.on("unhandledRejection", function (reason) {
  console.log("genommen", reason.message);
});
Promise.reject(new Error("mit-listener"));
