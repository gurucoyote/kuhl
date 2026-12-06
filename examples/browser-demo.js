// What a script can do with a running browser: no Playwright, no child
// process, only CDP over the socket the browser opened.
//
//   chromium --headless=new --remote-debugging-port=9222 about:blank &
//   ENDPOINT=http://127.0.0.1:9222 PAGE=https://example.com kuhl browser-demo.js
const browser = require('browser');
const path = require('path');

const endpoint = process.env.ENDPOINT || 'http://127.0.0.1:9222';
const target = process.env.PAGE || 'https://example.com';

const page = browser.attach(endpoint, { width: 1200, height: 900 });
console.log('browser:', page.browser());
page.goto(target);
console.log('title:', page.title());
console.log('url:', page.url());

const headings = page.eval(
  "Array.from(document.querySelectorAll('h1,h2')).map(function (h) { return h.tagName + ': ' + h.innerText; })"
);
headings.forEach(function (line) { console.log('  ' + line); });

const ax = page.ax();
console.log('ax-knoten:', ax.length);
console.log('erste:', JSON.stringify(ax.slice(0, 5)));

const shot = path.join(process.cwd(), 'browser-demo.png');
page.screenshot(shot);
console.log('screenshot:', shot);
page.close();
