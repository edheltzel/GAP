import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { chromium } from 'playwright-core';
import { serveSite } from './serve.mjs';

const chrome = process.env.CHROME_PATH || '/usr/bin/google-chrome';
const { base, close } = await serveSite(process.argv[2] || undefined);
const browser = await chromium.launch({ executablePath: chrome, args: ['--no-sandbox'] });

async function open(query = '', options = {}) {
  const page = await browser.newPage({ viewport: { width: 1280, height: 800 }, ...options });
  await page.addInitScript(() => {
    window.runs = [];
    window.contexts = 0;
    window.AudioContext = class extends AudioContext {
      constructor(...args) {
        super(...args);
        window.contexts++;
      }
      createBufferSource() {
        const source = super.createBufferSource();
        window.runs.push(source);
        source.addEventListener('ended', () => source.ended = true);
        return source;
      }
    };
  });
  await page.goto(base + '/' + query);
  if (options.javaScriptEnabled !== false) await page.locator('.press[data-ready]').waitFor();
  await page.evaluate(() => document.fonts.ready);
  assert.equal(await page.locator('#field [data-sheet]').count(), 7);
  return page;
}

async function selected(page, index) {
  for (const key of ['sheet', 'lamp']) {
    const active = page.locator(`#field [data-${key}][data-active]`);
    assert.equal(await active.getAttribute('data-' + key), String(index));
  }
  const output = page.locator('.press-destination:not([hidden])');
  assert.equal(await output.getAttribute('data-index'), String(index));
}

try {
  const page = await open();
  await selected(page, 0);
  const readme = readFileSync(new URL('../../README.md', import.meta.url), 'utf8');
  const agents = await page.locator('.press-destination').evaluateAll((items) =>
    items.map(el => [el.querySelector('strong').textContent, el.querySelector('code').textContent]),
  );
  assert.equal(agents.length, 7);
  for (const [agent, file] of agents) {
    assert.ok(readme.includes('| ' + agent + ' | `' + file + '`'), agent + ' destination differs from README');
  }
  const start = await page.locator('[data-sheet="0"]').boundingBox();
  await page.waitForFunction((x) => document.querySelector('[data-sheet="0"]').getBoundingClientRect().x > x + 5, start.x, { timeout: 8000 });
  await page.getByRole('button', { name: 'Pause tour' }).click();
  await page.waitForTimeout(4200);
  await selected(page, 1);
  await page.getByRole('button', { name: 'Previous agent' }).click();
  await selected(page, 0);
  await page.keyboard.press('ArrowLeft');
  await selected(page, 6);
  assert.ok((await page.locator('.press-destination:visible').innerText()).includes('~/.jcode/prompt-overlay.md'));
  await page.getByRole('button', { name: 'Next agent' }).click();
  await selected(page, 0);
  await page.getByRole('button', { name: 'Play tour' }).click();
  await page.locator('[data-sheet="1"][data-active]').waitFor({ timeout: 8000 });
  await page.getByRole('button', { name: 'Pause tour' }).focus();
  await page.locator('[data-tray="4"]').hover();
  await page.locator('[data-sheet="4"][data-active]').waitFor();
  await page.keyboard.press('ArrowRight');
  await selected(page, 5);
  await page.keyboard.press('Enter');
  await page.locator('[data-sheet="6"][data-active]').waitFor({ timeout: 8000 });
  await selected(page, 6);
  await page.locator('[data-tray="3"]').hover();
  await page.locator('[data-sheet="3"][data-active]').waitFor();
  await selected(page, 3);
  await page.locator('[data-tray="3"]').click();
  await page.locator('#field .forward').click();
  await selected(page, 4);
  await page.locator('#field .button').click();
  assert.ok(await page.getByRole('button', { name: 'Pause tour' }).isVisible());
  const sound = page.getByRole('button', { name: 'Printer sound' });
  assert.equal(await sound.getAttribute('aria-pressed'), 'false');
  assert.equal(await page.evaluate(() => window.contexts), 0);
  await sound.click();
  await page.waitForFunction(() => window.runs.length === 1);
  await selected(page, 4);
  assert.equal(await sound.getAttribute('aria-pressed'), 'true');
  const cycle = await page.evaluate(() => {
    const { buffer } = window.runs[0];
    const [carriage] = document.querySelector('.press-carriage').getAnimations();
    const [paper] = document.querySelector('[data-sheet][data-active]').getAnimations();
    const skew = carriage.startTime - paper.startTime;
    carriage.pause();
    carriage.currentTime = 350;
    return {
      ms: buffer.duration * 1000,
      peak: buffer.getChannelData(0).reduce((max, n) => Math.max(max, Math.abs(n)), 0),
      carriage: carriage.effect.getTiming().duration,
      paper: paper.effect.getTiming().duration,
      skew,
    };
  });
  assert.equal(cycle.skew, 0);
  assert.ok(cycle.peak > 0.01 && cycle.peak < 0.8);
  assert.ok(Math.abs(cycle.ms - cycle.carriage) < 1 && cycle.carriage === cycle.paper);
  await page.keyboard.press('ArrowRight');
  await selected(page, 5);
  const sweep = await page.locator('.press-carriage').evaluate((head) => {
    const [motion] = head.getAnimations();
    motion.pause();
    return [56, 183, 310].map((time) => {
      motion.currentTime = time;
      return new DOMMatrix(getComputedStyle(head).transform).e;
    });
  });
  assert.ok(sweep[0] < 1 && sweep[0] < sweep[1] && sweep[1] < sweep[2], 'A new print needs a full sweep');
  await page.waitForFunction(() => window.runs.length === 2 && window.runs[0].ended, null, { timeout: 500 });
  await sound.click();
  await page.waitForFunction(() => window.runs[1].ended, null, { timeout: 500 });
  assert.equal(await sound.getAttribute('aria-pressed'), 'false');
  await page.keyboard.press('ArrowLeft');
  assert.equal(await page.evaluate(() => window.runs.length), 2);
  await page.getByRole('button', { name: 'Play tour' }).click();
  await sound.click();
  await page.waitForFunction(() => window.runs.length === 3);
  assert.equal(await page.evaluate(() => window.contexts), 1);
  await page.evaluate(() => document.querySelector('#how').scrollIntoView({ behavior: 'instant' }));
  await page.waitForFunction(() => window.runs[2].ended, null, { timeout: 500 });
  await page.waitForTimeout(4200);
  await selected(page, 4);
  assert.equal(await page.evaluate(() => window.runs.length), 3);
  await page.close();

  for (const [query, reducedMotion] of [['?still=1', 'no-preference'], ['?t=2', 'no-preference'], ['', 'reduce']]) {
    const still = await open(query, { colorScheme: 'light', reducedMotion, viewport: { width: 390, height: 844 } });
    const figure = still.locator('#field');
    await selected(still, 0);
    assert.equal(await still.locator('.press-play').isVisible(), false);
    const illustratedPlay = figure.locator('.button');
    await illustratedPlay.click();
    await selected(still, 0);
    assert.notEqual(await illustratedPlay.evaluate(el => getComputedStyle(el).cursor), 'pointer');
    const stationary = await figure.evaluate(async (svg) => {
      const sheets = [...svg.querySelectorAll('[data-sheet]')];
      const pose = () => sheets.map(sheet => getComputedStyle(sheet).transform).join(';');
      const initial = pose();
      const until = performance.now() + 4200;
      while (performance.now() < until) {
        await new Promise(requestAnimationFrame);
        if (svg.getAnimations({ subtree: true }).length || pose() !== initial) return false;
      }
      return true;
    });
    assert.ok(stationary, 'Expected a still press for ' + (query || reducedMotion));
    await selected(still, 0);
    if (reducedMotion === 'reduce') {
      await still.getByRole('button', { name: 'Printer sound' }).click();
      await still.waitForFunction(() => window.runs.length === 1);
    }
    await still.getByRole('button', { name: 'Next agent' }).click();
    assert.equal(await figure.evaluate(svg => svg.getAnimations({ subtree: true }).length), 0);
    await selected(still, 1);
    assert.equal(await still.evaluate(() => document.documentElement.scrollWidth), 390);
    await still.close();
  }

  const staticPage = await open('', { javaScriptEnabled: false });
  assert.ok(await staticPage.locator('#field').isVisible());
  assert.equal(await staticPage.locator('.press-controls button:visible').count(), 0);
  console.log('PASS: press feed, synced audio, mute, tour, controls, still frames, mobile, no JS');
} finally {
  await browser.close();
  await close();
}
