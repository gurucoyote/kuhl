// process.exit from a timer runs the 'exit' handlers.
process.on("exit", (c) => console.log("exit", c));
setTimeout(() => process.exit(4), 1);
setTimeout(() => console.log("not reached"), 100);
