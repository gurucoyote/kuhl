// Weg 2 mit einer echten Anmeldung, Prüfseite: frischer Browser, der Zustand
// per storageState eingesetzt, direkt auf /app. Das ist der Fall, der zählt:
// gilt die Anmeldung noch? Ja, in allen drei Engines, samt HttpOnly-sid.
//
//   go run ./examples/profiles/login-server &
//   STATE=./state-login.json BROWSER=firefox kuhl --allow-process '*' examples/profiles/login-check.js
const pw = require('playwright-core');
const base = process.env.BASE || 'http://127.0.0.1:8123';
const stateFile = process.env.STATE || './state-login.json';
const name = process.env.BROWSER || 'chromium';

(async () => {
  const args = name === 'chromium' ? ['--no-sandbox', '--disable-gpu'] : [];
  const browser = await pw[name].launch({ headless: true, args });
  try {
    const ctx = await browser.newContext({ storageState: stateFile });
    const page = await ctx.newPage();
    await page.goto(base + '/app', { waitUntil: 'load', timeout: 30000 });
    await page.waitForFunction(() => {
      const w = document.getElementById('who');
      return w && w.textContent !== 'lade...';
    }, null, { timeout: 15000 });

    const cookies = await ctx.cookies();
    const idb = await page.evaluate(() => new Promise((resolve) => {
      const r = indexedDB.open('loginprobe', 1);
      r.onerror = () => resolve('ERROR');
      r.onupgradeneeded = () => resolve('DB-NEW');
      r.onsuccess = () => {
        if (!r.result.objectStoreNames.contains('s')) { resolve('STORE-MISSING'); return; }
        const g = r.result.transaction('s', 'readonly').objectStore('s').get('token');
        g.onsuccess = () => resolve(g.result === undefined ? 'MISSING' : String(g.result));
        g.onerror = () => resolve('ERROR');
      };
    }));
    console.log('check engine ' + name + ' state ' + stateFile);
    console.log('check who ' + (await page.textContent('#who')));
    console.log('check sid ' + cookies.filter(c => c.name === 'sid').length +
      ' remember ' + cookies.filter(c => c.name === 'remember').length);
    console.log('check localstorage ' + await page.evaluate(() => localStorage.getItem('token')));
    console.log('check idb ' + idb);
  } finally {
    await browser.close();
    console.log('check closed');
  }
})().catch(e => {
  console.log('check FAILED: ' + e.message);
  process.exit(1);
});
