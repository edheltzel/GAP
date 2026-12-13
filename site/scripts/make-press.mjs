import { writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

if (!process.argv[2]) throw new Error('Usage: node scripts/make-press.mjs <anatomy directory> --audit');
const kit = (name) => import(pathToFileURL(resolve(process.argv[2], 'kit', name + '.mjs')));
const k = await kit('iso-kit');
const G = await kit('lathe');
const A = await kit('audit');
const size = [640, 520];
const P = k.fitProjection([
  ...k.boxCorners({ x: 0, y: 0, w: 324, d: 154 }, 0, 111),
  ...k.boxCorners({ x: 14, y: 142, w: 296, d: 96 }, 42, 55),
  [56, 34, 242], [222, 34, 242],
], ...size, { pad: 23, azimuth: 57, elevation: 28 });
const press = A.recorder(P);
const repeat = (n, fn) => Array.from({ length: n }, (_, i) => fn(i)).join('');
const plane = (matrix, content) => `<g transform="${matrix}">${content}</g>`;
const top = (z, content, x = 0, y = 0) => plane(k.topMatrix([x, y], z, P), content);
const front = (y, z, content) => plane(k.sideMatrix([0, y], z, P, 'left'), content);
const side = (x, z, content) => plane(k.sideMatrix([x, 154], z, P, 'right'), content);
const rect = (x, y, w, h, r, cls) =>
  `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${r}" class="press-${cls}"/>`;
const use = (id, x, y) => `<use href="#press-${id}" x="${x}" y="${y}"/>`;
const screws = (x, y, w, h) => {
  const points = h ? k.corners({ x, y, w, d: h }, 0) : [[x, y], [x + w, y]];
  return points.map(([a, b]) => use('screw', a, b)).join('');
};
const vents = (x, y, n, length) => repeat(n, (i) => rect(x + 4.5 * i, y, 2.2, length, 1.1, 'slot'));
const lanes = (fn) => repeat(7, (i) => fn(42 + i * 40, i));
const active = (index) => index === 0 ? ' data-active=""' : '';

function block(name, material, [x, y, w, d, r], z, h, inner = '') {
  const plan = { x, y, w, d, r };
  const steps = r > 5 ? 5 : 3;
  const paths = k.slabOf(plan, z, h, P, steps, h > 5 ? 1.1 : 0);
  if (material === 'shell' && h >= 10) {
    inner += k.lineSvg(k.sideSeam(plan, z + 2.5, P, steps), { className: 'seam' });
  }
  const svg = k.solidSvg(paths, { className: material, inner });
  press.put({ name, at: [x + w / 2, y + d / 2, z + h / 2], svg,
    shapes: [press.solid(A.slab(plan, z, h, { name, ground: z === 0 }, steps))] });
}

const finish = `<style>
#field:root {
  color-scheme: light dark;
  --acc2: #5eead4;
  --mono: ui-monospace, monospace;
}

#field {
  display: block;
  width: 100%;
  user-select: none;
  --metal: light-dark(#eeeee9, #475e64);
  --line: light-dark(#3a494b, #a3bec2);
  --edge: light-dark(#687675, #93acb1);
  --joint: light-dark(#0a181b, #070e10);
  --paper: light-dark(#ffffff, #e6f6f4);
  --mark: #233a3f;
  --teal: #0f766e;
  --lamp: light-dark(#0acfba, var(--acc2));
  --stock: light-dark(#f8faf9, #adbec2);
  --ink: #607479;
  --seal: #62777b;
}

#field .press-shadow {
  fill: light-dark(#0a252650, #000c);
  filter: blur(12px);
}

#field .trim { --metal: light-dark(#839295, #36474d); }
#field .rubber { --metal: light-dark(#344447, #202e34); --line: #0b181c; }
#field .button { --metal: var(--lamp); --line: var(--teal); }
#field .iso-fill { fill: var(--joint); }
#field .iso-top { fill: var(--metal); }
#field .iso-shade { fill: color-mix(in srgb, var(--metal) var(--light), var(--joint)); }
#field [data-shade='0'] { --light: 53%; }
#field [data-shade='1'] { --light: 67%; }
#field [data-shade='2'] { --light: 78%; }
#field [data-shade='3'] { --light: 89%; }

#field .iso-line, .press-rim {
  fill: none;
  stroke: var(--line);
  stroke-linecap: round;
  stroke-linejoin: round;
  stroke-width: 0.9;
}

#field .iso-crease { stroke: var(--edge); }
#field .iso-bevel { stroke: #fff8; stroke-width: 0.7; }
#field .seam { stroke: var(--joint); opacity: 0.48; stroke-width: 0.65; }
.press-rim { stroke: var(--edge); stroke-width: 0.65; }
.press-steel { fill: #a7b3b5; }
.press-cut { fill: var(--joint); stroke: var(--joint); stroke-width: 0.8; }
.press-rib { fill: #485a61; }
.press-tick { fill: #c4d2d3; }
.press-well, .press-slot { fill: #0e1b20; stroke: #97b5be; stroke-width: 0.55; }
.press-slot { fill: #19292e; }
#field .brand { fill: #d5e0df; font: 650 22px var(--mono); }
.press-beam { fill: var(--lamp); }
.press-led { fill: var(--signal, #567078); }
#field [data-lamp][data-active] { --signal: var(--lamp); }
#field .master { --line: var(--teal); --ink: #638080; --seal: var(--teal); }
#field .master .iso-shade { fill: var(--paper); }
#field .filename { font: 650 20px var(--mono); fill: var(--mark); }
#field .fold { fill: var(--lamp); stroke: var(--teal); }
.press-ink { fill: var(--ink); }
.press-seal { fill: var(--seal); }
.press-stock { fill: var(--stock); stroke: var(--mark); stroke-width: 0.6; }
#field [data-sheet] { transform: translateY(-20px); }
#field [data-sheet][data-active] {
  transform: translateY(0);
  --stock: var(--lamp);
  --ink: var(--mark);
  --seal: var(--mark);
}
#field .stop { display: none; }
#field [data-lamp][data-active] use { filter: drop-shadow(0 0 3px var(--lamp)); }
</style>`;

const definitions = `<defs>
  <g id="press-screw"><circle r="2.5" class="press-well"/><circle r="1.6" class="press-steel"/><path d="M-1.1 1.1L1.1 -1.1" class="press-cut"/></g>
  <g id="press-wheel">${rect(-12, 0, 24, 9, 2, 'well')}${repeat(8, i => rect(-10.5 + i * 2.8, 1, 1.5, 7, .7, 'rib'))}</g>
  <g id="press-key">${rect(-7, -4, 14, 8, 2, 'well')}${rect(-4, -1.3, 8, 2.6, 1.3, 'led')}</g>
  <g id="press-receipt">
    ${rect(-16, 0, 32, 82, .7, 'stock')}
    ${rect(-12, 32, 24, 2, .7, 'ink')}
    ${[20, 13, 22, 16, 19, 12].map((w, i) => rect(-12, 38 + i * 4, w, 1.45, .5, 'ink')).join('')}
    ${rect(-12, 66, 24, 7, 1, 'seal')}
    ${repeat(7, i => rect(-13 + i * 4, 77, 2, 1.4, .3, 'ink'))}
  </g>
  <clipPath id="press-chute"><rect x="-17" width="34" height="84"/></clipPath>
  <linearGradient id="press-shadow" x2="0" y2="1"><stop stop-color="#030a12" stop-opacity=".7"/><stop offset="1" stop-color="#030a12" stop-opacity="0"/></linearGradient>
  <linearGradient id="press-light" x2="0" y2="1"><stop stop-color="#63ffe1" stop-opacity=".5"/><stop offset="1" stop-color="#63ffe1" stop-opacity="0"/></linearGradient>
</defs>`;

for (const [i, [x, y]] of k.corners({ x: 0, y: 0, w: 324, d: 154 }, 24).entries()) {
  block('foot' + i, 'rubber', [x - 15, y - 12, 30, 24, 6], 0, 5);
  block('mount' + i, 'trim', [x - 13, y - 10, 26, 20, 4], 5, 3);
}
block('plinth', 'trim', [4, 4, 316, 146, 10], 8, 5);
block('drawer', 'shell', [0, 0, 324, 154, 12], 13, 26,
  front(154, 39, screws(18, 13, 288, 0) + rect(111, 6, 102, 13, 4, 'slot') + rect(119, 8, 86, 4, 2, 'rib')) +
  side(324, 39, vents(28, 6, 22, 14) + screws(18, 13, 118, 0)));
block('gasket', 'rubber', [2, 2, 320, 150, 11], 39, 3);
block('feed', 'rubber', [0, 0, 324, 142, 9], 42, 21,
  front(142, 63, lanes(x => use('wheel', x, 4))) +
  side(324, 63, rect(35, 4, 95, 13, 2, 'rim') + screws(40, 10.5, 84, 0) +
    rect(48, 7, 15, 7, 1.5, 'well') + rect(51, 9, 9, 2, 1, 'rib') +
    repeat(19, i => rect(75 + i * 2.3, 7, i % 3 ? .7 : 1.5, 7, 0, 'rib'))));
block('left jamb', 'trim', [0, 142, 14, 12, 4], 42, 21);
block('right jamb', 'trim', [310, 142, 14, 12, 4], 42, 21);

block('tray', 'trim', [14, 142, 296, 96, 6], 42, 6,
  top(48, lanes(x => rect(x - 18, 144, 36, 85, 2.5, 'well') + repeat(5, j => rect(x - 13 + j * 6, 149, 2, 77, 1, 'rib')))));
block('catch', 'shell', [17, 230, 290, 6, 2], 48, 5,
  top(53, lanes(x => rect(x - 8, 232.2, 16, 1.6, .8, 'slot'))));
for (let i = 0; i <= 7; i++) {
  block('rail' + i, 'trim', [20 + i * 40, 143, 4, 86, 1], 48, 3);
}
lanes((x, i) => {
  const name = 'copy' + i;
  const svg = top(48.3, `<g data-tray="${i}" clip-path="url(#press-chute)"><g data-sheet="${i}"${active(i)}>
    ${use('receipt', 0, 0)}</g><rect x="-17" width="34" height="26" fill="url(#press-shadow)"/>
    <rect x="-17" width="34" height="84" fill="transparent"/></g>`, x, 142);
  press.put({ name, at: [x, 183, 48.3], svg, shapes: [press.solid(A.slab(
    { x: x - 16, y: 142, w: 32, d: 82, r: .7 }, 48, .3, { name }))] });
});

block('lip', 'trim', [1, 1, 322, 152, 10], 63, 4);
block('housing', 'shell', [0, 0, 324, 154, 12], 67, 31,
  front(154, 98, screws(17, 15, 290, 0) + lanes((x, i) =>
    `<g data-lamp="${i}"${active(i)}>${rect(x - 17, 7, 34, 17, 4, 'rim')}
        ${use('key', x, 15.5)}${screws(x - 12, 15.5, 24, 0)}</g>`)) +
  side(324, 98, rect(16, 4, 122, 23, 3, 'rim') + screws(22, 10, 110, 11) + vents(29, 9, 22, 13)));
block('lid seal', 'rubber', [2, 2, 320, 150, 11], 98, 3);
block('lid', 'shell', [0, 0, 324, 154, 12], 101, 10,
  top(111, rect(5, 5, 314, 144, 9, 'rim') + screws(12, 12, 300, 130) +
    vents(247, 16, 12, 40) + vents(21, 19, 4, 34) + vents(18, 100, 13, 29)));

block('backrest', 'trim', [49, 25, 180, 8, 3], 111, 68);
block('brace', 'shell', [43, 15, 192, 10, 4], 111, 14);
const frame = G.frameOf([56, 33, 242], [0, 1, 0], [1, 0, 0], [0, 0, -1]);
const page = [[0, 0], [142, 0], [166, 24], [166, 131], [0, 131]];
const typeset = plane(k.sideMatrix([56, 34], 242, P, 'left'),
  `<path d="M142 0V24H166Z" class="fold"/>
    <text x="16" y="34" class="filename">AGENTS.md</text>
    ${rect(16, 45, 134, 2, .4, 'seal')}
    ${[93, 112, 68, 101, 85, 114].map((width, i) => {
      const y = 57 + i * 9;
      return (i % 3 === 0 ? rect(16, y, 4, 4, .7, 'seal') : '') + rect(26, y, width, 3.5, 1, 'ink');
    }).join('')}
    <rect width="166" height="27" y="88" fill="url(#press-light)" transform="rotate(180 83 101.5)"/>
  `);
press.put({ name: 'master', at: [139, 33.5, 176],
  svg: k.solidSvg(G.prismOf(frame, page, 0, 1, P), { className: 'master', inner: typeset }),
  shapes: [press.solid(A.prism(frame, page, 0, 1, { name: 'master' }))] });
block('scanner', 'rubber', [50, 34, 178, 19, 2], 111, 16,
  top(127, rect(56, 35, 166, 4, 1, 'beam') + rect(62, 43, 154, 6, 1, 'rim')));
block('guide', 'trim', [50, 53, 178, 8, 2], 111, 11,
  front(61, 122, rect(59, 3, 160, 5, 1, 'well') + rect(63, 4.5, 152, 2, 1, 'rib')));
for (const x of [40, 228]) {
  block('stop' + x, 'shell', [x, 34, 10, 27, 2], 111, 22,
    top(133, repeat(5, i => rect(x + 2, 39 + i * 4, 6, 1.5, .5, 'slot'))));
}
block('ruler', 'trim', [20, 71, 284, 12, 2], 111, 1.5,
  top(112.5, repeat(69, i => rect(26 + 4 * i, 71, 1, i % 5 === 4 ? 8 : 4, 0, 'tick')) +
    `<g class="press-carriage" style="--travel:248px">
      ${rect(24, 71.2, 28, 11.6, 2, 'well')}
      ${rect(27, 73, 22, 8, 1, 'beam')}
      ${repeat(3, i => rect(34.5 + i * 3, 74.5, 1, 5, .5, 'slot'))}
    </g>`));
block('panel', 'trim', [89, 93, 216, 43, 5], 111, 3,
  top(114, screws(95, 100, 203, 29) + rect(103, 100, 68, 29, 3, 'well') +
    `<text x="116" y="122" class="brand">GAP</text>` + vents(180, 104, 5, 21)));
block('socket', 'rubber', [210, 99, 81, 31, 4], 114, 2);
for (const x of [213, 234]) {
  const direction = x === 213 ? 'back' : 'forward';
  const arrow = x === 213 ? 'M13 6L5 12.5L13 19' : 'M5 6L13 12.5L5 19';
  block('key' + x, 'shell ' + direction, [x, 102, 18, 25, 3], 116, 5,
    top(121, `<path d="${arrow}Z" class="press-cut"/>`, x, 102));
}
block('start', 'button', [255, 102, 33, 25, 3], 116, 6,
  top(122, '<path d="M268 108L279 114.5L268 121Z" class="press-cut go"/>' +
    '<path d="M266 108h4v13h-4zM273 108h4v13h-4z" class="press-cut stop"/>'));

A.settle(press, P);
A.auditOrExit(press, P);
if (!process.exitCode) {
  const parts = press.items.sort((a, b) => a.key - b.key).map(item => item.svg);
  const shadow = k.planOutline({ x: 0, y: 0, w: 324, d: 154, r: 14 }, 0, P);
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" id="field" viewBox="0 0 ${size.join(' ')}">
<title>GAP policy press: one AGENTS.md, seven copies</title>
${finish}
${definitions}
<path d="${shadow}" class="press-shadow"/>
${parts.join('\n')}
</svg>\n`;
  writeFileSync(new URL('../src/components/landing/press.svg', import.meta.url), svg);
}
