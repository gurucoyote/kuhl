# ui-tests: a UI test runner on Playwright

A runner in one file, a small web app to try it on, and a skill that turns a
told description ("I add a note, reload, and it is still there") into a test.
The tests are meant to be written by an LLM and reviewed by a human; no LLM
takes part in a run.

- `run.js`: the runner. Its options are listed at the top of the file.
- `app/`: a notes app, plain HTML and a server without dependencies.
- `tests/`: two tests, and the pattern for new ones.
- `SKILL.md`: how an agent gets from a description to an accepted test.

## Try it

The runner needs the package `playwright` 1.65 (its `expect` is not part of
`playwright-core`) and a browser:

    cd examples/ui-tests
    npm install --no-save playwright@1.65
    kuhl app/server.js &
    KUHL_CHROMIUM=/usr/bin/chromium kuhl --allow-process '*' run.js

    PASS Notes: add and delete: green
    PASS Notes: search: green

`CHANNEL=msedge` or `CHANNEL=chrome` takes an installed browser instead of a
path, `BROWSER=firefox` or `BROWSER=webkit` one that Playwright downloaded (see
`docs/playwright-install.md`). `node run.js` works as well.

For another app, set `BASE_URL` and name the test files. An app behind a login
gets a `storageState` file through `STATE`; `examples/profiles` shows how to
make one. The app's framework does not matter: tests find elements by role and
visible name, so an app that works with a screen reader is easy to test.

## A test

    exports.title = 'Notes: search';
    exports.counterCheck = {
      sabotage: ({ page }) => page.addInitScript(...),   // break the app
      message: 'other notes are hidden',                 // the expect that must turn red
    };
    exports.run = async ({ page, expect }) => { ... };

Every `expect` carries a message, `expect(locator, 'message')`, so a red line
names the step. `sabotage` runs before the test and gets the same argument.

## Accepting a test

`--accept` answers whether a green test means anything:

1. The source keeps the rules: no fixed waits, no CSS selectors, no selection by
   position, no caught errors. `// allowed: <reason>` on the line makes an
   exception that a reviewer can see.
2. Three runs are green. Sometimes green is reported as `FLAKY`.
3. The counter-check is red, and for the stated reason. A test that stays green
   while the app is broken is rejected.

A red run writes `results/<test>.txt` in the current directory (`RESULTS_DIR`
moves it): the error, console errors and failed requests, and the structure of
the page.

## Page contents

`--explore`, `explore()` and the reports print page contents, and an LLM may
read them. They do so only for this machine and for origins named in
`EXPLORE_ALLOWED=https://test.example.com`. That list belongs to test systems
without real personal data; the runner checks the address, not the data. Values
of password fields are replaced. The error line of a red test is not covered.

## Limits

- The source rules are a text search, not a parser.
- `explore` lists selectors for the main page, not for frames.
- A test ends after 120 seconds.
- `--no-sandbox` is passed to Chromium, as in the other examples: use it on apps
  you trust.
