setTimeout(function () {
  process.exitCode = 4;
  process.stdout.write("timer\n");
}, 0);
process.stdout.write("sync\n");
