#!/bin/sh
# Run the SvelteKit-blocker probes under the given binary (default: node) and
# compare the output with the expected files. Every probe is a minimal case of
# a bug that stopped thule-turnier / old SvelteKit projects under kuhl.
# Usage: sh check.sh [path-to-kuhl-or-node]
set -eu

dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
bin=${1:-node}
extra=""
case "$(basename -- "$bin")" in
  kuhl*)
    extra="--allow-process $(CDPATH= cd -- "$(dirname -- "$bin")" && pwd)/$(basename -- "$bin")"
    ;;
esac

for name in wasm-global v8-report stream-from-buffer urlsearchparams-subclass child-unref; do
  timeout 15 "$bin" $extra "$dir/$name.js" | diff -u "$dir/expected-$name.txt" -
done
echo "ok: $bin"
