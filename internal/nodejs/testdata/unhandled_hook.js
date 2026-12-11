// With an 'unhandledRejection' listener the run goes on and ends with 0.
process.on("unhandledRejection", (reason) => console.log("hook", reason.message));
Promise.reject(new Error("seen"));
setTimeout(() => console.log("still running"), 10);
