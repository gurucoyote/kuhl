// Weg 1, Leseseite: dasselbe Verzeichnis wie persistent-save.js, ein neuer
// Browserprozess. Was hier steht, hat den ersten Prozess überlebt; ein
// Sitzungs-Cookie (ohne Ablauf) fehlt, das ist der Punkt der Messung.
//
//   PROFILE=./prof-demo kuhl --allow-process '*' examples/profiles/persistent-read.js
const pw = require('playwright-core');
const dir = process.env.PROFILE || './prof-demo';

(async () => {
  const ctx = await pw.chromium.launchPersistentContext(dir, {
    headless: true,
    args: ['--no-sandbox', '--disable-gpu'],
  });
  const page = ctx.pages()[0] || await ctx.newPage();
  await page.goto('https://example.com', { waitUntil: 'load', timeout: 30000 });
  const cookies = await ctx.cookies();
  const mine = cookies.filter(c => c.name === 'pwtest');
  console.log('read cookies-total ' + cookies.length + ' pwtest ' + mine.length);
  mine.forEach(c => console.log('read cookie ' + c.name + '=' + c.value + ' domain=' + c.domain));
  console.log('read session-cookies ' + cookies.filter(c => c.expires === -1).length);
  console.log('read doc-cookie ' + await page.evaluate(() => document.cookie));
  console.log('read localstorage ' + await page.evaluate(() => localStorage.getItem('lskey')));
  await ctx.close();
  console.log('read closed');
})().catch(e => {
  console.log('read FAILED: ' + e.message);
  process.exit(1);
});
