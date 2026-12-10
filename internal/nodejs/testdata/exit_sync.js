// After process.exit in the main code nothing queued runs, only 'exit'.
process.on("exit", (c) => console.log("exit", c));
setTimeout(() => console.log("not printed"), 0);
setImmediate(() => console.log("not printed either"));
process.exit(5);
