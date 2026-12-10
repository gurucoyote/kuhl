// A throw inside an async function that nobody catches: the classic slip.
async function work() { throw new Error("aus-async"); }
work();
