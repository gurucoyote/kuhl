setTimeout(function () {
  process.stdout.write("timer\n");
  process.exit(3);
}, 0);
process.stdout.write("sync\n");
