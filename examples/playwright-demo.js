// Ein Playwright-Skript, unverändert: kuhl startet den Browser nur, weil
// --allow-process den Pfad erlaubt, und playwright-core macht den Rest.
//
//   KUHL_CHROMIUM=/usr/bin/chromium \
//   kuhl --allow-process /usr/bin/chromium examples/playwright-demo.js
var chromium = require("playwright-core").chromium;

chromium.launch({ executablePath: process.env.KUHL_CHROMIUM, args: ["--no-sandbox"] })
  .then(async function (browser) {
    var page = await browser.newPage();
    await page.setContent(
      "<title>Knoten</title><h1 id=t>Salto</h1><input id=name>" +
      "<button id=b onclick=\"document.getElementById('t').textContent='Hallo '+document.getElementById('name').value\">Gruss</button>"
    );
    console.log("title: " + (await page.title()));
    await page.fill("#name", "Kuhl");
    await page.click("#b");
    console.log("h1: " + (await page.locator("#t").innerText()));
    await page.screenshot({ path: "knoten.png" });
    await browser.close();
    console.log("closed");
  }, function (e) {
    console.error("launch failed: " + e.message);
    process.exit(1);
  });
