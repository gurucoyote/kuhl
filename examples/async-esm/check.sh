#!/bin/sh
# Run the async-ESM probe under the given binary (default: node) and compare
# both outputs byte-for-byte with the expected files.
# Usage: sh check.sh [path-to-kuhl-or-node]
set -eu

dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
bin=${1:-node}

"$bin" "$dir/main.mjs" | diff -u "$dir/expected-main.txt" -
"$bin" "$dir/require-esm.cjs" | diff -u "$dir/expected-require.txt" -
echo "ok: $bin"
