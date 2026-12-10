// Weg 2, Schreibseite: ein normaler Kontext setzt zwei Cookies (eines mit
// Ablauf, eines als Sitzungs-Cookie) und einen localStorage-Eintrag, danach
// geht storageState als JSON auf die Platte. Die Engine wählt BROWSER.
//
//   BROWSER=chromium kuhl --allow-process '*' examples/profiles/state-save.js
//   STATE=./state.json BROWSER=firefox kuhl --allow-process '*' examples/profiles/state-load.js
const pw = require('playwright-core');
const fs = require('fs');
const name = process.env.BROWSER || 'chromium';
const file = process.env.STATE || ('./state-' + name + '.json');

(async () => {
  const args = name === 'chromium' ? ['--no-sandbox', '--disable-gpu'] : [];
  const browser = await pw[name].launch({ headless: true, args });
  try {
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    await page.goto('https://example.com', { waitUntil: 'load', timeout: 30000 });
    await page.evaluate(() => {
      document.cookie = 'pwtest=alpha; path=/; max-age=3600';
      document.cookie = 'sess=beta; path=/';
      localStorage.setItem('lskey', 'lsval');
    });
    const state = await ctx.storageState();
    fs.writeFileSync(file, JSON.stringify(state, null, 2));
    console.log('save engine ' + name + ' cookies ' + state.cookies.length +
      ' origins ' + state.origins.length + ' bytes ' + JSON.stringify(state).length);
    state.cookies.forEach(c => console.log('save cookie ' + c.name + '=' + c.value + ' domain=' + c.domain));
    state.origins.forEach(o => console.log('save origin ' + o.origin + ' ls ' + o.localStorage.length));
  } finally {
    await browser.close();
    console.log('save closed');
  }
})().catch(e => {
  console.log('save FAILED: ' + e.message);
  process.exit(1);
});
