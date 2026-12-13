import fs from 'node:fs';
import path from 'node:path';
import { chromium } from 'playwright-core';
import { serveSite } from './serve.mjs';

const widths = [375, 768, 1280];
const themes = ['light', 'dark'];
const shots = process.env.SHOTS_DIR ? path.resolve(process.env.SHOTS_DIR) : null;
const groups = ['.site-header__bar', '.site-header__actions', '.stage', '.cta', '.hero__cta', '.section', '.section-head', '.tui-gallery', '.cells', '.closing', '.site-footer__bar'];
let failed = 0;
const check = (ok, label) => {
  if (!ok) failed++;
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${label}`);
};

if (shots) fs.mkdirSync(shots, { recursive: true });
const site = await serveSite();
const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH || '/usr/bin/google-chrome' });
try {
  const reference = await browser.newPage({ colorScheme: 'light', reducedMotion: 'reduce' });
  await reference.goto(new URL('../design/index.html', import.meta.url).href);
  const palette = () => reference.evaluate(() => getComputedStyle(document.documentElement).colorScheme);
  check(await palette() === 'light', 'reference starts in system light');
  await reference.click('#theme');
  check(await palette() === 'dark', 'explicit dark overrides system light');
  await reference.reload();
  check(await palette() === 'dark', 'reference keeps dark on reload');
  check(await reference.locator('#theme').evaluate(el => getComputedStyle(el).transitionDuration === '0s'), 'reference respects reduced motion');
  await reference.close();
  const gallery = await browser.newPage();
  await gallery.goto(site.base + '/?still=1');

  for (const [width, slot] of [[944, 884], [949, 432], [1432, 432], [1536, 464]]) {
    await gallery.setViewportSize({ width, height: 900 });
    const actual = await gallery.locator('.tui-gallery figure').nth(1).evaluate(el => el.getBoundingClientRect().width);
    check(Math.abs(actual - slot) < 2, width + ': gallery slot ' + actual);
  }
  await gallery.setViewportSize({ width: 950, height: 900 });
  const fallback = await gallery.locator('.tui-gallery figure button img').nth(1).getAttribute('sizes');
  const conditions = [...fallback.matchAll(/\(min-width: .*?\) (?=calc)/g)].map(m => m[0]);
  check(conditions.length === 2 && await gallery.evaluate(queries => queries.every(q => matchMedia(q).media !== 'not all' && !matchMedia(q).matches), conditions), 'fallback reserves room for a classic scrollbar');
  await gallery.addStyleTag({ content: 'html { font-size: 20px }' });
  for (const [width, slot] of [[950, 889], [1536, 708]]) {
    await gallery.setViewportSize({ width, height: 900 });
    const actual = await gallery.locator('.tui-gallery figure').nth(1).evaluate(el => el.getBoundingClientRect().width);
    check(Math.abs(actual - slot) < 2, width + ': large-font gallery slot ' + actual);
  }
  await gallery.close();
  for (const reduced of [false, true]) {
    for (const width of widths) {
      for (const theme of themes) {
        if (reduced && theme === 'light') continue;
        const name = `${width}-${theme}${reduced ? '-reduced' : ''}`;
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: reduced ? 'reduce' : 'no-preference' });
        await context.addInitScript((value) => localStorage.setItem('gap-theme', value), theme);
        const page = await context.newPage();
        await page.goto(site.base + '/', { waitUntil: 'load' });
        await page.evaluate(async () => {
          await document.fonts.ready;
          document.querySelectorAll('img[loading="lazy"]').forEach((img) => (img.loading = 'eager'));
          await Promise.all([...document.images].map((img) => img.decode().catch(() => {})));
        });
        const report = await page.evaluate((groups) => {
          const visible = (el) => {
            const s = getComputedStyle(el);
            const r = el.getBoundingClientRect();
            return s.visibility !== 'hidden' && s.display !== 'none' && r.width > 0 && r.height > 0;
          };
          const skip = (el) => el.closest('[popover], .press-art, .sr, .skip, .shot-full');
          const wide = document.documentElement.scrollWidth - innerWidth;
          const outside = [];
          for (const el of document.querySelectorAll('main *, header *, footer *')) {
            if (skip(el) || !visible(el) || !el.childNodes.length) continue;
            const r = el.getBoundingClientRect();
            if (r.left < -0.5 || r.right > innerWidth + 0.5) outside.push(el.tagName.toLowerCase() + '.' + el.className);
            if (el.scrollWidth > el.clientWidth + 1 && getComputedStyle(el).overflowX === 'visible' && el.clientWidth > 0 && !/^(svg|path|g|img|picture)$/i.test(el.tagName)) {
              const text = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
              if (text) outside.push('clipped text ' + el.tagName.toLowerCase() + '.' + el.className);
            }
          }
          const overlaps = [];
          for (const sel of groups) {
            for (const parent of document.querySelectorAll(sel)) {
              const kids = [...parent.children].filter((el) => visible(el) && !skip(el) && getComputedStyle(el).position !== 'absolute');
              for (let i = 0; i < kids.length; i++) {
                for (let j = i + 1; j < kids.length; j++) {
                  const a = kids[i].getBoundingClientRect();
                  const b = kids[j].getBoundingClientRect();
                  const x = Math.min(a.right, b.right) - Math.max(a.left, b.left);
                  const y = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
                  if (x > 1.5 && y > 1.5) overlaps.push(`${sel}: ${kids[i].className || kids[i].tagName} x ${kids[j].className || kids[j].tagName}`);
                }
              }
            }
          }
          const btn = document.querySelector('.btn, .btn-primary');
          return { wide, outside: [...new Set(outside)].slice(0, 8), overlaps, theme: document.documentElement.dataset.theme, transition: btn ? getComputedStyle(btn).transitionDuration : '' };
        }, groups);
        check(await page.evaluate(() => ['how', 'packages', 'terminal', 'safe'].every(id => document.querySelector('#' + id + ' h2#' + id + '-title')) && !!document.querySelector('#packages-title #utilities #utilities-title')), name + ': legacy heading links');
        check(report.theme === theme, `${name}: theme is ${report.theme}`);
        check(report.wide <= 0, `${name}: no sideways scroll (${report.wide}px)`);
        check(!report.outside.length, `${name}: nothing outside the viewport${report.outside.length ? ' ' + report.outside.join(', ') : ''}`);
        check(!report.overlaps.length, `${name}: no overlapping boxes${report.overlaps.length ? ' ' + report.overlaps.join(', ') : ''}`);
        if (reduced) check(/^0s(, 0s)*$/.test(report.transition), `${name}: button transitions off (${report.transition})`);
        if (shots) await page.screenshot({ path: path.join(shots, `${name}.png`), fullPage: true });
        await context.close();
      }
    }
  }
} finally {
  await browser.close();
  await site.close();
}
if (failed) {
  console.error(`${failed} layout check(s) failed`);
  process.exit(1);
}
