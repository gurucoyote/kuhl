// Generic loadability probe: require the module named in argv[2] and report
// what came back. Fails loudly if the load itself throws.
var name = process.argv[2];
var mod = require(name);
console.log("loaded", typeof mod, mod && typeof mod === "object" ? Object.keys(mod).length : "-");
