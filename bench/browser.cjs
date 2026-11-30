// Drives a real browser (Chromium, through Playwright) against a dashboard.
//
//   node bench/browser.cjs load <url> <wpsd|live> <runs>   time cold page loads
//   node bench/browser.cjs hold <url> <seconds>            keep one tab open; count traffic
//
// Prints one JSON object. Needs the "playwright" (or "playwright-core") package.
// Set PW_CHANNEL=chromium to use the full Chromium build instead of the headless shell.
"use strict";

let chromium;
try { ({ chromium } = require("playwright")); } catch { ({ chromium } = require("playwright-core")); }

const launch = () => chromium.launch(process.env.PW_CHANNEL ? { channel: process.env.PW_CHANNEL } : {});

// When is the page useful? When the last-heard list has rows on screen.
const READY = {
  // WPSD shows a "Loading Live Data..." spinner in #lastHeard until its table arrives.
  wpsd: () => !!document.querySelector("#lastHeard table tr td"),
  live: () => !!document.querySelector("#heard tr td.c-call"),
};

async function traffic(page) {
  // Count every byte the browser receives, including the open event stream.
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Network.enable");
  const t = { requests: 0, bytes: 0 };
  cdp.on("Network.requestWillBeSent", () => { t.requests++; });
  cdp.on("Network.dataReceived", (e) => { t.bytes += e.encodedDataLength; });
  cdp.on("Network.loadingFinished", () => {});
  return t;
}

async function load(url, kind, runs) {
  const browser = await launch();
  const out = [];
  try {
    for (let i = 0; i < runs; i++) {
      const ctx = await browser.newContext(); // fresh cache every run
      const page = await ctx.newPage();
      const t = await traffic(page);
      const t0 = Date.now();
      await page.goto(url, { waitUntil: "commit", timeout: 60000 });
      await page.waitForFunction(READY[kind], null, { timeout: 60000, polling: 50 });
      const readyMs = Date.now() - t0;
      out.push({ readyMs, requests: t.requests, bytes: t.bytes });
      await ctx.close();
    }
  } finally {
    await browser.close();
  }
  return { mode: "load", url, kind, runs: out };
}

async function hold(url, seconds) {
  const browser = await launch();
  try {
    const page = await (await browser.newContext()).newPage();
    const t = await traffic(page);
    await page.goto(url, { waitUntil: "load", timeout: 60000 });
    const r0 = t.requests, b0 = t.bytes;
    await page.waitForTimeout(seconds * 1000);
    return { mode: "hold", url, seconds, requests: t.requests - r0, bytes: t.bytes - b0 };
  } finally {
    await browser.close();
  }
}

(async () => {
  const [mode, url, a, b] = process.argv.slice(2);
  let res;
  if (mode === "load") res = await load(url, a, Number(b || 5));
  else if (mode === "hold") res = await hold(url, Number(a || 60));
  else throw new Error("usage: browser.cjs load <url> <wpsd|live> <runs> | hold <url> <seconds>");
  console.log(JSON.stringify(res));
})().catch((e) => { console.error(String(e.message || e).split("\n")[0]); process.exit(1); });
