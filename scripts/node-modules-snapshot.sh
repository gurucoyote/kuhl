#!/bin/sh
# Writes the list of core module names a node reports, as testdata for the
# surface test. The snapshot is committed so the test needs no network; refresh
# it when the target line moves.
#
#   scripts/node-modules-snapshot.sh [node-binary] [version]
set -e
node=${1:-node}
version=${2:-}
if [ -z "$version" ]; then
	version=$("$node" -p 'process.versions.node')
fi
out=$(dirname "$0")/../internal/nodejs/testdata/node26-modules.json
"$node" -e '
  var out = { node: process.argv[2], note: "builtinModules of node " + process.argv[2] + "; regenerate with scripts/node-modules-snapshot.sh", modules: require("module").builtinModules.slice().sort() };
  console.log(JSON.stringify(out, null, 1));
' "$version" > "$out"
echo "wrote $out for node $version"
