---
name: ui-test-from-description
description: Turn a told description of what a user does in a web app ("I add ..., then I see ...") into an accepted UI test, or repair a red one. Use when someone describes a flow that should be tested, hands over a manual checklist, or a UI test and its report are red.
---

# A UI test from a description

Input is plain language, output is an accepted test and a short report. Options
and the shape of a test are in `README.md`; read `tests/add-and-delete.js` first.
Call the runner as `kuhl --allow-process '*' run.js`.

What belongs to one app only (address, login, how to get a throwaway instance,
quirks) goes into `PROJECT.md` next to the tests. Read it first if it exists, and
write down there what the next test needs to know.

## Limits

- What you print goes to the provider of the LLM. Work only against a system the
  user named as free of real personal data. If data looks real, stop and say so.
- `EXPLORE_ALLOWED` is the user's to set. Never read passwords or `STATE` files.
- Tests that add, change or delete run only where the data may be lost.

## 1. Take the description apart

Number the steps. For each one: what the person does, and what on the screen shows
that it worked. Gaps come in three kinds:

- **The app knows** (labels, the way to a page, messages, required fields): do not
  ask, look in step 2.
- **No result is named** ("then I save"): add the obvious visible one, such as the
  message, the entry in the list, the state after a reload. Report it as added.
- **Only a person knows** (what is right, which role is meant): ask if the test
  would otherwise check something else, else report the assumption.

Done when every step has something to observe. One flow is one test.

## 2. Explore

`--explore=<path>` prints a page. For the states behind it, write a throwaway test
that goes there and calls `await explore('step 3')` after each step.

If the app differs from the description:

- **Other words or another way, same result:** follow the app and report it.
- **The described result does not come:** do not bend the test to the app. Look at the
  report and the server's answer first, data or setup may be the cause. Then tell the
  person, without calling it a bug, and leave the step out as open.

Done when every element the test uses had one good selector. For the others, ask for
a name in the app instead of writing CSS. `no area` means a click cannot work: use the
keyboard, for example `press('ArrowDown')` to open a custom select.

## 3. Write

- Every expectation from step 1 is an `expect` with a message in the words of the
  description.
- The test makes its own data, named `TEST-${Date.now()}-...` with an umlaut and a
  special character, and deletes it at the end. It never relies on an empty list.
- Saved means: still there after `page.reload()`.
- `toBeHidden` is green on an empty page too. Check something visible next to it.
- Wait for the state that makes the next step possible, never for time. Usual
  suspects: a dialog that moves the focus shortly after opening, a list that loads
  in pages (find your entry through the search), messages that queue up (reload
  after the preparation).
- `counterCheck` breaks the most important claim. Saving and deleting: `page.route`
  answers that method with 500 and passes the rest on with `r.fallback()`. Selecting
  and searching: `page.addInitScript` swallows the event in the capture phase.

## 4. Accept

`--accept <file>`, then a plain run with `BROWSER=firefox` and `BROWSER=webkit`.

- Counter-check stayed green: the test misses the fault. Improve the test, do not
  sharpen the sabotage.
- Counter-check red for another reason: the sabotage hits too early, or the test is
  flaky. `--repeat=10` tells.
- FLAKY: a state is missing that has to be waited for. Repeat ten times after the fix.

## 5. Report

Each sentence of the description and the `expect` that covers it; what you added or
assumed; where the app differs; what the counter-check breaks; the result per browser;
every `// allowed:`. The test is finished when a person has read the diff.

## Repairing a red test

Read `results/<test>.txt`. If only the interface changed, change selectors and ways,
never what is expected. If the app no longer does what the test asks for, the test stays
red and the finding goes to the person. Then step 4.
