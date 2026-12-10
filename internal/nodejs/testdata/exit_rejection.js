// An unhandled rejection runs 'exit' with 1.
process.on("exit", (c) => console.log("exit", c));
setTimeout(() => console.log("not reached"), 100);
Promise.reject(new Error("nobody"));
