// Weg 1, Schreibseite: ein persistentes Profil anlegen, example.com besuchen,
// ein Cookie mit Ablauf und einen localStorage-Eintrag setzen.
// Lauf 2 (persistent-read.js) öffnet dasselbe Verzeichnis in einem neuen
// Prozess und liest beides zurück.
//
//   PROFILE=./prof-demo kuhl --allow-process '*' examples/profiles/persistent-save.js
const pw = require('playwright-core');
const dir = process.env.PROFILE || './prof-demo';

(async () => {
  const ctx = await pw.chromium.launchPersistentContext(dir, {
    headless: true,
    args: ['--no-sandbox', '--disable-gpu'],
  });
  const page = ctx.pages()[0] || await ctx.newPage();
  await page.goto('https://example.com', { waitUntil: 'load', timeout: 30000 });
  await page.evaluate(() => {
    document.cookie = 'pwtest=alpha; path=/; max-age=3600';
    localStorage.setItem('lskey', 'lsval');
  });
  const cookies = await ctx.cookies();
  const mine = cookies.filter(c => c.name === 'pwtest');
  console.log('save cookies-total ' + cookies.length + ' pwtest ' + mine.length);
  mine.forEach(c => console.log('save cookie ' + c.name + '=' + c.value + ' domain=' + c.domain));
  console.log('save doc-cookie ' + await page.evaluate(() => document.cookie));
  console.log('save localstorage ' + await page.evaluate(() => localStorage.getItem('lskey')));
  await ctx.close();
  console.log('save closed');
})().catch(e => {
  console.log('save FAILED: ' + e.message);
  process.exit(1);
});
