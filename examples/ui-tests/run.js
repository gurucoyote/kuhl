// A small UI test runner on Playwright, made for tests that an LLM writes and a
// human reviews. No LLM takes part in a run. See README.md and SKILL.md.
//
//   kuhl --allow-process '*' run.js [options] [test files]   default: tests/*.js
//
//   --explore=<path>  print a page as text: its structure and one selector per control
//   --check           check the source of the tests against the rules, no browser
//   --repeat=<n>      run each test n times; sometimes green counts as red
//   --accept          --check, three runs, and the counter-check, which has to turn red
//   --headed          show the browser
//
// Environment: BASE_URL (default http://127.0.0.1:8130/), BROWSER (chromium,
// firefox, webkit), CHANNEL (chrome, msedge), KUHL_CHROMIUM (path of a browser),
// STATE (a storageState file, see examples/profiles), EXPLORE_ALLOWED.
const fs = require('fs');
const path = require('path');

const env = process.env;
const baseURL = env.BASE_URL || 'http://127.0.0.1:8130/';
const options = {}, files = [];
for (const arg of process.argv.slice(2)) {
  const m = /^--(explore|repeat)=(.+)$|^--(check|accept|headed)$/.exec(arg);
  if (m) options[m[1] || m[3]] = m[2] || true;
  else if (arg.startsWith('-')) usage(`unknown option ${arg}`);
  else files.push(path.resolve(arg));
}
const repeat = Number(options.repeat || (options.accept ? 3 : 1));
if (!(Number.isInteger(repeat) && repeat > 0)) usage('--repeat needs a number above 0');

function usage(problem) {
  console.error(`run.js: ${problem}. The options are listed at the top of run.js.`);
  process.exit(2);
}

// --- source rules ---

const RULES = [
  [/\.waitForTimeout\s*\(|\bsetTimeout\s*\(/g, 'fixed wait; wait for something visible with expect'],
  [/\.(locator|waitForSelector|\$|\$\$)\s*\(/g, 'CSS or XPath selector; use getByRole, getByLabel or getByTestId'],
  [/\.(first|last|nth)\s*\(/g, 'selection by position; name the element'],
  [/\bforce\s*:\s*true/g, 'force skips the check that a person could use the element'],
  [/\.catch\s*\(|\bcatch\s*[({]/g, 'a caught error can turn a red test green'],
  [/\bexpect\s*\(\s*await\b/g, 'expect(await ...) looks only once; expect(locator) waits'],
  [/\bexplore\s*\(/g, 'explore() is for writing a test, not for the finished one'],
];

// shortcut: a text search, not a parser. Code inside ${...} and regular
// expressions with quotes are not understood.
function check(source) {
  const blank = (s) => s.replace(/[^\n]/g, ' ');
  const code = source.replace(/\/\/[^\n]*|\/\*[\s\S]*?\*\/|(["'`])(?:\\[\s\S]|(?!\1)[^\\])*?\1/g, blank);
  const lines = source.split('\n'), found = [];
  for (const [pattern, text] of RULES) {
    for (const m of code.matchAll(pattern)) {
      const line = code.slice(0, m.index).split('\n').length;
      if (!/\/\/ allowed: \S/.test(lines[line - 1])) found.push(`line ${line}: ${text}`);
    }
  }
  if (!/\bexpect\s*\(/.test(code)) found.push('no expect');
  if (!/\bcounterCheck\b/.test(code)) found.push('no counterCheck');
  return found;
}

// --- pages as text ---

// The output may be read by an LLM, so page contents are only printed for this
// machine and for origins named in EXPLORE_ALLOWED (comma separated).
function assertAllowed(page) {
  const allowed = (env.EXPLORE_ALLOWED || '').split(',').filter(Boolean).map((a) => new URL(a.trim()).origin);
  for (const frame of page.frames()) {
    if (!frame.url() || frame.url().startsWith('about:')) continue;
    const { origin, hostname } = new URL(frame.url());
    if (!['127.0.0.1', 'localhost', '[::1]'].includes(hostname) && !allowed.includes(origin)) {
      throw new Error(`contents of ${origin} are not printed; only test systems without real personal data belong in EXPLORE_ALLOWED`);
    }
  }
}

async function structure(page) {
  assertAllowed(page);
  let text = await page.locator('body').ariaSnapshot({ timeout: 5000 });
  for (const field of await page.locator('input[type=password]').all()) {
    const secret = await field.inputValue();
    if (secret) text = text.split(secret).join('***');
  }
  assertAllowed(page); // again: a frame may have loaded meanwhile
  return text || '(empty)';
}

const CONTROLS = 'a[href], button, input:not([type=hidden]), select, textarea, summary, [role=button], [role=link], [role=tab], '
  + '[role=menuitem], [role=option], [role=checkbox], [role=radio], [role=switch], [role=combobox], [contenteditable=true], [onclick]';

async function explore(page, reason) {
  const tree = await structure(page);
  const good = [], bad = [];
  for (const control of await page.locator(CONTROLS).all()) {
    const state = await control.evaluate((e) => (e.closest('[aria-hidden=true], [inert]') || !e.checkVisibility({ visibilityProperty: true }) ? 'hidden'
      : e.getBoundingClientRect().width * e.getBoundingClientRect().height ? 'shown' : 'no area, use the keyboard'));
    if (state === 'hidden') continue;
    const best = await control.normalize(), selector = String(best);
    const problem = state !== 'shown' ? state
      : (await best.count()) !== 1 || /\.(nth|first|last)\(/.test(selector) ? 'several alike'
        : /(^|\.)locator\(/.test(selector) ? 'no role with a name' : '';
    (problem ? bad : good).push(`- ${selector}${problem ? ` (${problem})` : ''}`);
  }
  console.log([`EXPLORED: ${reason || 'page'}`, `Address: ${page.url().split('?')[0]}`, '', 'Structure:', tree,
    '', 'Selectors:', ...good, '', 'No good selector (ask for a name or a test id in the app):', ...(bad.length ? bad : ['- none'])].join('\n'));
}

// --- running ---

// One run in a fresh context. With sabotage it is the counter-check: red is
// expected and leaves no report.
async function attempt(browser, test, sabotage) {
  const context = await browser.newContext({ baseURL, storageState: env.STATE });
  const seen = [];
  context.on('console', (m) => { if (m.type() === 'error') seen.push(`console: ${m.text()}`); });
  context.on('response', (r) => { if (r.status() >= 400) seen.push(`HTTP ${r.status()} ${r.request().method()} ${r.url().split('?')[0]}`); });
  let timer;
  try {
    const page = await context.newPage();
    const { expect } = require('playwright/test');
    const ctx = { page, context, expect, env, explore: (reason) => explore(page, reason) };
    try {
      if (sabotage) await sabotage(ctx);
      // A page whose script hangs would keep expect waiting for ever.
      const limit = new Promise((_, no) => { timer = setTimeout(() => no(new Error('stopped after 120 s')), 120000); });
      await Promise.race([test.run(ctx), limit]);
      return { ok: true };
    } catch (e) {
      const error = String((e && e.message) || e).replace(/\x1b\[[0-9;]*m/g, '').split('Call log:')[0].split('\n').map((l) => l.trim()).filter(Boolean).join(' | ');
      if (!sabotage) await report(page, test, error, seen);
      return { ok: false, error };
    }
  } finally {
    clearTimeout(timer);
    await context.close();
  }
}

async function report(page, test, error, seen) {
  const file = path.join(env.RESULTS_DIR || path.join(process.cwd(), 'results'), test.name + '.txt');
  const tree = await structure(page).catch((e) => `(${e.message.split('\n')[0]})`);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, [`FAIL ${test.title}`, `Error: ${error}`, '', 'Seen in the browser:', ...(seen.length ? seen : ['nothing']), '', 'Structure of the page:', tree, ''].join('\n'));
  console.log(`  report: ${file}`);
}

async function judge(browser, test) {
  const runs = [];
  for (let i = 0; i < repeat; i++) runs.push(await attempt(browser, test));
  const red = runs.filter((r) => !r.ok);
  if (red.length) return { ok: false, text: (red.length < repeat ? `FLAKY, red in ${red.length} of ${repeat} runs: ` : '') + red[0].error };
  if (!options.accept) return { ok: true, text: repeat > 1 ? `${repeat} times green` : 'green' };
  // A test proves something only if it turns red, for the stated reason, when the app is broken.
  if (!test.counterCheck) return { ok: false, text: 'no counterCheck' };
  const { sabotage, message } = test.counterCheck;
  const broken = await attempt(browser, test, sabotage);
  if (broken.ok) return { ok: false, text: 'counter-check stayed green: the test does not notice the fault' };
  if (!broken.error.includes(message)) return { ok: false, text: `counter-check red for another reason, expected "${message}": ${broken.error}` };
  return { ok: true, text: `${repeat} times green, counter-check red as expected` };
}

async function main() {
  const dir = path.join(__dirname, 'tests');
  if (!files.length && !options.explore) files.push(...fs.readdirSync(dir).filter((f) => f.endsWith('.js')).sort().map((f) => path.join(dir, f)));
  let failed = 0, runnable = files;
  if (options.check || options.accept) {
    runnable = files.filter((file) => {
      const found = check(fs.readFileSync(file, 'utf8'));
      console.log(`SOURCE ${path.basename(file)}: ${found.length ? 'FAIL' : 'PASS'}${found.map((f) => `\n  ${f}`).join('')}`);
      return !found.length;
    });
    failed = files.length - runnable.length;
    if (options.check) return failed;
  }
  const tests = options.explore
    ? [{ name: 'explore', title: `explore ${options.explore}`, run: async ({ page }) => { await page.goto(options.explore); await page.waitForLoadState('networkidle'); await explore(page); } }]
    : runnable.map((file) => ({ name: path.basename(file, '.js'), title: path.basename(file), ...require(file) }));
  if (!tests.length) return failed;

  const engine = env.BROWSER || 'chromium';
  const browser = await require('playwright-core')[engine].launch({
    headless: !options.headed, channel: env.CHANNEL, executablePath: env.KUHL_CHROMIUM, args: engine === 'chromium' ? ['--no-sandbox'] : [],
  });
  try {
    for (const test of tests) {
      const { ok, text } = await judge(browser, test);
      if (!ok) failed++;
      if (!ok || !options.explore) console.log(`${ok ? 'PASS' : 'FAIL'} ${test.title}: ${text}`);
    }
  } finally {
    await browser.close();
  }
  return failed;
}

main().then((failed) => process.exit(failed ? 1 : 0), (e) => { console.error(`run.js: ${e.message}`); process.exit(2); });
