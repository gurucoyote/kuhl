// A rejection nobody handles fails the run (exit 1); a late .catch in the same
// turn and a handled async error do not.
Promise.reject(new Error("caught late")).catch(() => console.log("late catch ok"));
(async () => { await null; throw new Error("handled"); })().catch(() => console.log("async catch ok"));
setTimeout(() => { Promise.reject(new Error("nobody")); }, 5);
setTimeout(() => console.log("not reached"), 50);
