# Agents Guide for kuhl

A node lookalike in one Go binary: goja runs the JavaScript, Go supplies the
Node.js surface. Code, comments, identifiers and commit messages are English;
documents meant for Martin are German.

## What it is for

1. A harness gets a runtime it recognises (`node`-shaped: argv, require, ENOENT,
   promises, exit codes) without getting a shell. This is the akmesh direction:
   the agent gets a tool, not the system.
2. API testing in the manner of Bruno: a spec with pre-request, request, tests
   and post-response, signed and asserted in one process. Compatibility with
   Bruno is not a goal; covering what an API test does is.
3. A page through CDP without a browser library: attach, navigate, read, click,
   fill, screenshot.

The name is from the Bazaarat deck: Kuhl is a seed dragon of Ennea, "Knotenbinder
und Wächter des Ostens" (DrachenNamen.txt line 32; canon: Atilio↔Kuhl).

## Layout

- `cmd/kuhl/`: the command line (flags like node, own error prefix `kuhl:`).
- `internal/nodejs/`: runtime, CommonJS loader, core modules (`*.go`), embedded
  JS modules in `jsmodules/`, bootstrap in `js/`.
- `internal/browser/cdp/`: CDP transport and page layer. `ws.go` and
  `client.go` are COPIES shared with suntoad (see below); `page.go` is ours.
- `examples/`: the spec runner and a browser demo, both runnable.
- `internal/nodejs/testdata/`: the scripts the tests execute.

## Build, test, prove

    go build -o bin/kuhl ./cmd/kuhl
    go test ./...

Tests build the binary and run it: output, stderr and exit code are what they
assert. `.github/workflows/ci.yml` runs build, tests (ubuntu, Windows) and
the lint job (gofmt, vet, tidy, staticcheck, govulncheck) on every push; a test
that cannot run on a runner skips with the reason in the log instead of failing.
macOS is not in the matrix since 09.12.2026: there is no Mac here, so a red
macOS job could only be guessed at; its platform files stay in the tree. Fifteen scripts also run under real `node` when it is installed, and
`TestBrowserAgainstRealChromium` starts a headless Chromium and drives it.
A change is done when a test exercised it, not when it compiles.

## Boundaries

- `child_process` exists, but only for the Playwright path and only on request:
  `spawn`/`execFile`/`spawnSync`/`execFileSync` start a program that was named
  with `--allow-process`, never a shell (`shell: true` is refused), and every
  child is killed when the run ends. Without an allow list the module loads and
  each start fails with `ERR_CHILD_PROCESS_BLOCKED`. Everything else a script
  needs is a function the host provides (`http`, `browser`).
- The browser module attaches to a browser that runs already; it never starts
  one.
- `process.version` reports `v22.11.0` because scripts check it; the truth is in
  `process.versions`.

## Copies shared with suntoad

`internal/browser/cdp/ws.go` and `client.go` are identical to suntoad's
`internal/render/cdp/{ws.go,client.go}` (suntoad is a sibling checkout;
`KOPIE_OTHER` names a different one). No shared module: kuhl must not pull
suntoad's dependencies (tcell, pdfkit) into its module graph.

- `scripts/cdp-sync.sh check|pull|push [repo]` compares or copies, and rewrites
  both `COPIES.txt` files.
- `TestCopiesAreMarked` fails when a copy was edited without being carried over.
  Never silence it by editing the hash: run the script.
- The same script and test live in suntoad, so either side can run them.

## Copy of goja_nodejs/url

`internal/nodeurl` is goja_nodejs/url copied at the version in go.mod and fixed
in place (IPv6 brackets, origin); every change is marked `kuhl:` and listed in
`internal/nodeurl/doc.go`. Do not import `goja_nodejs/url` alongside it: both
register the core module `url`. When upstream carries the fixes, drop the copy
and let `url_ipv6.js` in TestSameAsRealNode prove it.

## Tracker

`bd` in this repository, prefix `kuhl`. After changing a ticket:
`bd export -o .beads/issues.jsonl`, stage that file, commit it.

## Git

Public repository (`github.com/gurucoyote/kuhl`). Commit per topic, imperative
one-line message. Pushing is Martin's call, not a step of the work: prepare the
commits, then say what is ready.

Nothing personal goes in: no `/root` or `/home` paths, no credentials, no notes
meant for one machine. A local path in a test or a plan breaks for a stranger
and describes this setup; take it from the environment instead.
