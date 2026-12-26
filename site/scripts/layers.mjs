// Layer wording check. Reads the built site in dist/ (run `npm run build`
// first). The landing page and the docs must send a new user to a personal
// config, and may tell them to edit `global/AGENTS.md` only under "Maintain GAP
// core". The link check does not read wording, so this does. Each rule is
// checked inside its own section, found by element id, so a phrase elsewhere
// on the page cannot satisfy it.

import fs from 'node:fs';
import path from 'node:path';

const failures = [];

function page(name) {
  const file = path.resolve('dist', name, 'index.html');
  if (fs.existsSync(file)) return fs.readFileSync(file, 'utf8');
  failures.push(`/${name}: no built page`);
  return '';
}

/** Where the element with this id opens, or -1. */
const at = (html, id, tag = '[a-z0-9]+') => html.search(new RegExp(`<${tag}(\\s[^>]*)?\\sid="${id}"`));

/** The text from the element with id `from` up to the element with id `to`, tags replaced by spaces. */
function section(html, name, from, to) {
  const start = at(html, from);
  const end = at(html, to);
  if (start < 0 || end < start) {
    failures.push(`${name}: no section from #${from} to #${to}`);
    return undefined;
  }
  return html.slice(start, end).replace(/<[^>]+>/g, ' ').replace(/&nbsp;/g, ' ').replace(/\s+/g, ' ');
}

function expect(text, where, { has = [], lacks = [] }) {
  if (text === undefined) return;
  for (const p of has) if (!text.includes(p)) failures.push(`${where}: missing "${p}"`);
  for (const p of lacks) if (text.includes(p)) failures.push(`${where}: says "${p}"`);
}

const landing = page('');
if (landing) {
  if (landing.includes('global/AGENTS.md')) failures.push('/: tells a user to edit global/AGENTS.md');
  expect(section(landing, '/', 'setup', 'packages'), '/#setup', { has: ['gap policy init', 'personal config'] });
}

const docs = page('docs');
if (docs) {
  expect(section(docs, '/docs/', 'set-up-a-personal-config', 'how-sync-layers-it'), '/docs/#set-up-a-personal-config', {
    has: ['gap policy init'],
    lacks: ['global/AGENTS.md'],
  });
  expect(section(docs, '/docs/', 'write-your-first-rule', 'maintain-gap-core'), '/docs/#write-your-first-rule', {
    has: ['personal config', '~/.config/gap/policy/AGENTS.md'],
    lacks: ['global/AGENTS.md'],
  });
  // The edit step for core must sit inside the core maintenance section.
  expect(section(docs, '/docs/', 'maintain-gap-core', 'set-up-codex-once-per-machine'), '/docs/#maintain-gap-core', {
    has: ['personal config', 'global/AGENTS.md'],
  });
  const core = at(docs, 'maintain-gap-core');
  const edit = at(docs, 'step-1-edit-globalagentsmd', 'h3');
  if (edit < 0 || edit < core || edit > at(docs, 'set-up-codex-once-per-machine')) {
    failures.push('/docs/: the core edit step is not under "Maintain GAP core"');
  }
}

for (const f of failures) console.log(`FAIL ${f}`);
console.log(failures.length ? 'FAIL' : 'PASS');
process.exit(failures.length ? 1 : 0);
