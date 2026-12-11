globalThis.runs = (globalThis.runs || 0) + 1;
module.exports = { runs: globalThis.runs, isMain: require.main === module, mainIsEntry: require.main.filename.endsWith("main.js") };
