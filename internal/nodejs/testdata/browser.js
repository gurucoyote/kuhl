// The browser module against a real browser: attach, navigate, read text, click,
// read the accessibility tree, take a screenshot. The browser is started by the
// TEST, not by kuhl - the module itself only ever attaches.
const browser = require('browser');
const fs = require('fs');

const page = browser.attach(process.env.ENDPOINT, { width: 1000, height: 800 });
console.log('browser:', page.browser().split('/')[0]);
page.goto(process.env.PAGE_URL);
console.log('title:', page.title());
console.log('vorher:', page.eval("document.getElementById('x').textContent"));
page.click('#b');
console.log('nachher:', page.eval("document.getElementById('x').textContent"));
console.log('text:', page.text().replace(/\s+/g, ' ').trim());
const ax = page.ax();
console.log('ax-knoten:', ax.length >= 4, ax.some(function (n) { return n.name === 'Kuhl bindet'; }));
page.fill('#f', 'knoten-42');
console.log('feld:', page.eval("document.getElementById('f').value"));
page.screenshot('shot.png');
console.log('shot:', fs.statSync('shot.png').size > 1000);
page.close();
