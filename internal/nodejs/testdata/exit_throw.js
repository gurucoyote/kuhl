// An uncaught exception and an unhandled rejection still run 'exit' with 1.
process.on("exit", (c) => console.log("exit", c));
setTimeout(() => console.log("not reached"), 100);
throw new Error("uncaught");
