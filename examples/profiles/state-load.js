// Weg 2, Leseseite: frischer Browser, der Zustand kommt über
// newContext({storageState}). Der Sitzungs-Cookie ist hier mit dabei, anders
// als beim Profilverzeichnis. Dieselbe Datei funktioniert in jeder Engine.
//
//   STATE=./state.json BROWSER=webkit kuhl --allow-process '*' examples/profiles/state-load.js
const pw = require('playwright-core');
const name = process.env.BROWSER || 'chromium';
const state = process.env.STATE || ('./state-' + name + '.json');
const target = process.env.URL || 'https://example.com';

(async () => {
  const args = name === 'chromium' ? ['--no-sandbox', '--disable-gpu'] : [];
  const browser = await pw[name].launch({ headless: true, args });
  try {
    const ctx = await browser.newContext({ storageState: state });
    const page = await ctx.newPage();
    await page.goto(target, { waitUntil: 'load', timeout: 30000 });
    const cookies = await ctx.cookies();
    const mine = cookies.filter(c => c.name === 'pwtest');
    console.log('load engine ' + name + ' state ' + state);
    console.log('load cookies-total ' + cookies.length + ' pwtest ' + mine.length);
    console.log('load session-cookies ' + cookies.filter(c => c.expires === -1).length);
    console.log('load doc-cookie ' + await page.evaluate(() => document.cookie));
    console.log('load localstorage ' + await page.evaluate(() => localStorage.getItem('lskey')));
  } finally {
    await browser.close();
    console.log('load closed');
  }
})().catch(e => {
  console.log('load FAILED: ' + e.message);
  process.exit(1);
});
