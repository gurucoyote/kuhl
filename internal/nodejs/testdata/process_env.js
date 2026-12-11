// process.env stores strings, as in node.
process.env.KUHL_N = 1;
process.env.KUHL_U = undefined;
console.log(typeof process.env.KUHL_N, process.env.KUHL_N, process.env.KUHL_U, 'KUHL_N' in process.env);
delete process.env.KUHL_N;
console.log(process.env.KUHL_N, 'KUHL_N' in process.env, Object.keys(process.env).includes('KUHL_U'));
