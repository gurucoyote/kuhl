# sveltekit-blockers: kleine Proben für die Blocker alter SvelteKit-Projekte

Ein minimales Projekt ohne Abhängigkeiten, das je Blocker einen kleinen Fall
zeigt, der unter kuhl falsch war und unter node richtig ist. Jede Probe druckt
wenige Zeilen; `check.sh` vergleicht sie byte-genau mit `expected-*.txt`.

- `wasm-global.js`: ein WebAssembly-Modul mit exportierter globaler Variable
  (`exports.__heap_base.value`), wie es-module-lexer in Vite 2 liest.
- `v8-report.js`: `v8.startupSnapshot` und
  `process.report.getReport().header`, das Vite 5 und import-meta-resolve beim
  Laden fragen.
- `stream-from-buffer.js`: `Readable.from(Buffer)` muss ein Chunk sein, nicht
  ein Byte pro Chunk (node-fetch Body in SvelteKits fetch-Polyfill).
- `urlsearchparams-subclass.js`: `class X extends URLSearchParams` behält
  seinen Prototyp, auch hinter einem Proxy (SvelteKits `Headers`).
- `child-unref.js` mit `child-sleeper.js`: ein `child.unref()`-ter Prozess
  hält den Lauf nicht offen (esbuild-Service).

## Messung

Im Verzeichnis `examples/sveltekit-blockers`:

    sh check.sh node
    sh check.sh ../../bin/kuhl
