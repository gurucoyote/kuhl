// 'beforeExit' when the loop drains, again after the work it scheduled; 'exit'
// sees process.exitCode and may change it.
process.exitCode = 3;
let rounds = 0;
process.on("beforeExit", (c) => {
  console.log("beforeExit", c, ++rounds);
  if (rounds === 1) setTimeout(() => console.log("scheduled by beforeExit"), 1);
});
process.on("exit", (c) => {
  console.log("exit", c, process.exitCode);
  process.exitCode = 6;
});
