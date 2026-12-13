import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { chromium } from 'playwright-core';

const root = path.resolve(process.argv[2] || 'dist');
const chrome = process.env.CHROME_PATH || '/usr/bin/google-chrome';
const runs = Number(process.env.RUNS || 5);
const DCL_SLACK_MS = 150;
const FCP_OVER_CONTROL_MS = 100;
const FCP_OVER_CONTROL_PCT = 0.25;
const FCP_MS = 1500;
const FIRST_FRAME_MS = 3000;
const SETTLE_MS = 2000;
const WINDOW_MS = 5500;
const FCP_EXTRA_PAIRS = 6; // short page/control pairs, FCP only, to damp noise under load

function serve(dir) {
  return http.createServer((req, res) => {
    const url = decodeURIComponent((req.url || '/').split('?')[0]);
    if (url === '/__control') {
      const html = fs
        .readFileSync(path.join(dir, 'index.html'), 'utf8')
        .replace(/<svg [^>]*id="field"[^>]*>[\s\S]*?<\/svg>/, '')
        .replace(/<script type="module"[^>]*>[\s\S]*?<\/script>/g, '')
        .replace(/<link[^>]*rel="preload"[^>]*>/g, '');
      res.setHeader('content-type', 'text/html; charset=utf-8');
      res.end(html);
      return;
    }
    let file = path.join(dir, url);
    if (url.endsWith('/')) file = path.join(file, 'index.html');
    else if (!path.extname(file)) {
      if (fs.existsSync(file + '.html')) file += '.html';
      else if (fs.existsSync(path.join(file, 'index.html'))) file = path.join(file, 'index.html');
    }
    fs.readFile(file, (err, data) => {
      if (err) {
        res.statusCode = 404;
        res.end('not found');
        return;
      }
      const types = {
        '.html': 'text/html; charset=utf-8',
        '.css': 'text/css',
        '.js': 'text/javascript',
        '.svg': 'image/svg+xml',
        '.woff2': 'font/woff2',
      };
      res.setHeader('content-type', types[path.extname(file)] || 'application/octet-stream');
      res.setHeader('cache-control', 'no-store');
      res.end(data);
    });
  });
}

const sampler = () => {
  window.__frames = [];
  const poll = () => {
    const field = document.querySelector('svg#field');
    if (field?.querySelectorAll('[data-sheet]').length === 7 && field.querySelector('.master')) {
      const { x, y, width, height } = field.getBoundingClientRect();
      if (width && height && field.getBBox().width > 0) window.__frames.push([performance.now(), x, y, width, height]);
    }
    requestAnimationFrame(poll);
  };
  requestAnimationFrame(poll);
};

async function once(browser, base, route = '/', windowMs = WINDOW_MS) {
  const context = await browser.newContext({
    viewport: { width: 1280, height: 800 },
    deviceScaleFactor: 1,
    colorScheme: 'dark',
  });
  const page = await context.newPage();
  const client = await context.newCDPSession(page);
  await client.send('Network.enable');
  await client.send('Network.setCacheDisabled', { cacheDisabled: true });
  await client.send('Network.emulateNetworkConditions', {
    offline: false,
    latency: 150,
    downloadThroughput: 1.6e6 / 8,
    uploadThroughput: 750e3 / 8,
  });
  await client.send('Emulation.setCPUThrottlingRate', { rate: 4 });
  const fonts = [];
  client.on('Network.requestWillBeSent', (e) => {
    if (/\.woff2(\?|$)/.test(e.request.url)) fonts.push(e.request.url);
  });
  const warnings = [];
  page.on('console', (m) => {
    if (/preload/i.test(m.text())) warnings.push(m.text());
  });
  await page.addInitScript(() => localStorage.setItem('gap-theme', 'dark'));
  await page.addInitScript(sampler);
  await page.goto(base + route, { waitUntil: 'commit' });
  await page.waitForFunction((ms) => performance.now() > ms, windowMs, { timeout: 60000, polling: 100 });
  const data = await page.evaluate(() => ({
    frames: window.__frames,
    dcl: performance.getEntriesByType('navigation')[0].domContentLoadedEventEnd,
    fcp: performance.getEntriesByType('paint').find((e) => e.name === 'first-contentful-paint')?.startTime ?? null,
    preloads: [...document.querySelectorAll('link[rel=preload]')].map((l) => ({
      as: l.getAttribute('as'),
      type: l.getAttribute('type'),
      crossorigin: l.hasAttribute('crossorigin'),
      href: l.href,
    })),
  }));
  await context.close();
  const { frames } = data;
  const last = frames.at(-1);
  const moved = frames.findLastIndex((frame) => frame.slice(1).some((value, i) => Math.abs(value - last[i + 1]) > 1));
  return {
    dcl: data.dcl,
    fcp: data.fcp,
    first: frames[0]?.[0] ?? null,
    stable: frames[moved + 1]?.[0] ?? null,
    fonts,
    preloads: data.preloads,
    warnings,
  };
}

const med = (a) => {
  const v = a.filter((x) => x != null).sort((x, y) => x - y);
  if (v.length < a.length) return null;
  return v[Math.floor((v.length - 1) / 2)];
};

const server = serve(root);
await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
const base = `http://127.0.0.1:${server.address().port}`;
const browser = await chromium.launch({ executablePath: chrome, args: ['--no-sandbox', '--disable-dev-shm-usage'] });

const results = [];
const controls = [];
for (let i = 0; i < runs; i++) {
  results.push(await once(browser, base));
  controls.push(await once(browser, base, '/__control', 1500));
}
// Extra short pairs for the FCP comparison only (page and control, alternating).
const pairs = results.map((r, i) => [r.fcp, controls[i].fcp]);
for (let i = 0; i < FCP_EXTRA_PAIRS; i++) {
  const p = await once(browser, base, '/', 1500);
  const c = await once(browser, base, '/__control', 1500);
  pairs.push([p.fcp, c.fcp]);
}
await browser.close();
server.close();

const lines = [];
let failed = false;
const check = (ok, text) => {
  if (!ok) failed = true;
  lines.push(`${ok ? 'ok  ' : 'FAIL'} ${text}`);
};
const f = (v) => (v == null ? 'never' : v.toFixed(0) + 'ms');

const first = med(results.map((r) => r.first));
const fcp = med(pairs.map((p) => p[0]));
const dcl = med(results.map((r) => r.dcl));
const afterDcl = med(results.map((r) => (r.first != null ? r.first - r.dcl : null)));
const settle = med(results.map((r) => (r.stable != null && r.first != null ? r.stable - r.first : null)));
lines.push(`runs=${runs} fcp=${f(fcp)} press=${f(first)} dcl=${f(dcl)} settled=${f(settle)}`);
const ctl = med(pairs.map((p) => p[1]));
const over = med(pairs.map((p) => (p[0] != null && p[1] != null ? p[0] - p[1] : null)));
lines.push(`fcp pairs page/control (${pairs.length}): ${pairs.map((p) => `${f(p[0])}/${f(p[1])}`).join(' ')}`);
const overBudget = Math.max(FCP_OVER_CONTROL_MS, FCP_OVER_CONTROL_PCT * (ctl ?? 0));
check(over != null && over <= overBudget, `first contentful paint ${f(fcp)} is ${f(over)} over the no-hero control (${f(ctl)}) <= ${f(overBudget)} (max of ${FCP_OVER_CONTROL_MS}ms and ${FCP_OVER_CONTROL_PCT * 100}% of control)`);
check(fcp != null && fcp <= FCP_MS, `first contentful paint ${f(fcp)} <= ${FCP_MS}ms after navigation start (loose backstop)`);
check(afterDcl != null && afterDcl <= DCL_SLACK_MS, `first non-empty frame ${f(first)} is ${f(afterDcl)} after DOMContentLoaded (${f(dcl)}) <= ${DCL_SLACK_MS}ms`);
check(first != null && first <= FIRST_FRAME_MS, `first non-empty frame ${f(first)} <= ${FIRST_FRAME_MS}ms after navigation start`);
check(settle != null && settle <= SETTLE_MS, `press within 1px of final position and size ${f(settle)} after first frame <= ${SETTLE_MS}ms`);

// Network log: runs are independent, a font problem in any run fails.
const r0 = results[0];
const pre = r0.preloads.filter((p) => p.as === 'font');
for (const p of pre) {
  check(p.crossorigin && p.type === 'font/woff2', `preload ${path.basename(p.href)} has crossorigin and type=font/woff2`);
}
for (const [i, r] of results.entries()) {
  const preUrls = new Set(r.preloads.filter((p) => p.as === 'font').map((p) => p.href));
  const counts = new Map();
  for (const u of r.fonts) counts.set(u, (counts.get(u) || 0) + 1);
  for (const u of preUrls) {
    const n = counts.get(u) || 0;
    check(n === 1, `run ${i + 1} preloaded ${path.basename(u)} fetched ${n}x (want exactly 1)`);
  }
  for (const [u, n] of counts) {
    if (n !== 1) check(false, `run ${i + 1} font ${path.basename(u)} fetched ${n}x (want exactly 1)`);
  }
  check([...counts.values()].every((n) => n === 1), `run ${i + 1} ${counts.size} woff2 file(s) fetched, each exactly once`);
  check(r.warnings.length === 0, `run ${i + 1} no preload console warnings${r.warnings.length ? ': ' + r.warnings[0] : ''}`);
}

console.log(lines.join('\n'));
console.log(failed ? 'FAIL' : 'PASS');
if (failed) process.exit(1);
