// Weg 2 mit einer echten Anmeldung, Schreibseite: über das Formular
// anmelden, dann den Zustand als JSON sichern, IndexedDB eingeschlossen.
// Lauf 2 (login-check.js) setzt die Datei in einen frischen Browser.
//
//   go run ./examples/profiles/login-server &
//   BASE=http://127.0.0.1:8123 kuhl --allow-process '*' examples/profiles/login-save.js
const pw = require('playwright-core');
const fs = require('fs');
const base = process.env.BASE || 'http://127.0.0.1:8123';
const name = process.env.BROWSER || 'chromium';
const file = process.env.STATE || './state-login.json';

(async () => {
  const args = name === 'chromium' ? ['--no-sandbox', '--disable-gpu'] : [];
  const browser = await pw[name].launch({ headless: true, args });
  try {
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    await page.goto(base + '/login', { waitUntil: 'load', timeout: 30000 });
    await page.fill('#user', 'martin');
    await page.fill('#pass', 'geheim');
    await Promise.all([
      page.waitForURL('**/app', { timeout: 15000 }),
      page.click('#go'),
    ]);
    await page.waitForFunction(() => {
      const w = document.getElementById('who');
      return w && w.textContent.indexOf('angemeldet') === 0;
    }, null, { timeout: 15000 });
    await page.waitForTimeout(500);

    const state = await ctx.storageState({ indexedDB: true });
    const json = JSON.stringify(state, null, 2);
    fs.writeFileSync(file, json);
    console.log('save engine ' + name + ' who ' + (await page.textContent('#who')) +
      ' bytes ' + json.length);
    state.cookies.forEach(c => console.log('save cookie ' + c.name + '=' + c.value +
      ' httpOnly=' + c.httpOnly + ' expires=' + c.expires));
    state.origins.forEach(o => console.log('save origin ' + o.origin +
      ' ls ' + o.localStorage.length + ' idb ' + (o.indexedDB ? o.indexedDB.length : 0)));
  } finally {
    await browser.close();
    console.log('save closed');
  }
})().catch(e => {
  console.log('save FAILED: ' + e.message);
  process.exit(1);
});
