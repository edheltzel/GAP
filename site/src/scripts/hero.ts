import { createPrinterSound, printMotion } from './press-cycle';

const press = document.querySelector<HTMLElement>('.press')!;
const art = press.querySelector<SVGSVGElement>('#field')!;
const controls = press.querySelector<HTMLElement>('.press-controls')!;
const play = controls.querySelector<HTMLButtonElement>('.press-play')!;
const sound = controls.querySelector<HTMLButtonElement>('.press-sound')!;
const carriage = art.querySelector<SVGGElement>('.press-carriage')!;
const readout = press.querySelector<HTMLElement>('.press-readout')!;
const stations = Array.from(readout.querySelectorAll<HTMLElement>('[data-index]'), (label, i) => ({
  label,
  sheet: press.querySelector<SVGGElement>(`[data-sheet="${i}"]`)!,
  lamp: press.querySelector<SVGGElement>(`[data-lamp="${i}"]`)!,
}));
const media = matchMedia('(prefers-reduced-motion: reduce)');
const params = new URLSearchParams(location.search);
const frozen = params.get('still') === '1' || params.has('t');
let current = 0;
let timer: number | undefined;
let inView = false;
let paused = false;
let previewing = false;
let hover: number | undefined;
let printer: ReturnType<typeof createPrinterSound> | undefined;
let pendingPreview: Promise<void> | undefined;

function stopPrint() {
  pendingPreview = undefined;
  printer?.stop();
  art.getAnimations({ subtree: true }).forEach(animation => animation.cancel());
}

function print(index: number) {
  pendingPreview = undefined;
  if (!inView || document.hidden) return;
  const start = sound.ariaPressed === 'true' ? printer?.play() : undefined;
  if (!media.matches && !frozen) printMotion(carriage, stations[index].sheet, start ?? performance.now());
}

function schedule() {
  window.clearTimeout(timer);
  const still = media.matches || frozen;
  play.hidden = still;
  play.setAttribute('aria-label', paused ? 'Play tour' : 'Pause tour');
  readout.setAttribute('aria-live', paused || still ? 'polite' : 'off');
  press.toggleAttribute('data-paused', paused);
  press.toggleAttribute('data-still', still);
  if (!inView || document.hidden) {
    window.clearTimeout(hover);
    previewing = false;
    stopPrint();
  } else if (!paused && !still && !previewing) {
    timer = window.setTimeout(() => select(current + 1), 3600);
  }
}

function select(index: number) {
  const next = (index + stations.length) % stations.length;
  schedule();
  if (current === next) return;
  stations[current].sheet.getAnimations().forEach(animation => animation.cancel());
  print(next);
  current = next;
  for (const [i, { label, sheet, lamp }] of stations.entries()) {
    label.hidden = current !== i;
    sheet.toggleAttribute('data-active', current === i);
    lamp.toggleAttribute('data-active', current === i);
  }
}

function step(delta: number) {
  window.clearTimeout(hover);
  paused = true;
  select(current + delta);
}

for (const target of art.querySelectorAll<SVGGElement>('[data-tray], [data-lamp]')) {
  const index = Number(target.dataset.tray ?? target.dataset.lamp);
  target.addEventListener('pointerenter', (event) => {
    if (event.pointerType !== 'mouse' || paused || media.matches || frozen) return;
    previewing = true;
    schedule();
    hover = window.setTimeout(() => select(index), 120);
  });
  target.addEventListener('pointerleave', () => {
    window.clearTimeout(hover);
    previewing = false;
    schedule();
  });
  target.addEventListener('click', () => {
    if (paused && index === current) print(index);
    else step(index - current);
  });
}

art.querySelector('.back')?.addEventListener('click', () => step(-1));
art.querySelector('.forward')?.addEventListener('click', () => step(1));
art.querySelector('.button')?.addEventListener('click', () => {
  if (!play.hidden) play.click();
});

controls.querySelectorAll<HTMLButtonElement>('[data-step]').forEach((button) => {
  button.addEventListener('click', () => step(Number(button.dataset.step)));
});
play.addEventListener('click', () => {
  window.clearTimeout(hover);
  previewing = false;
  paused = !paused;
  if (paused) stopPrint();
  else print(current);
  schedule();
});

sound.hidden = typeof AudioContext !== 'function';
sound.addEventListener('click', async () => {
  if (sound.ariaPressed === 'true') {
    sound.ariaPressed = 'false';
    pendingPreview = undefined;
    printer?.mute();
    return;
  }
  sound.ariaPressed = 'true';
  try {
    printer ??= createPrinterSound();
    const ready = printer.resume();
    pendingPreview = ready;
    await ready;
    if (pendingPreview === ready) {
      print(current);
      schedule();
    }
  } catch {
    pendingPreview = undefined;
    sound.querySelector('span')!.textContent = 'No audio';
    sound.ariaPressed = 'false';
    sound.title = 'Printer sound unavailable';
    sound.setAttribute('aria-label', sound.title);
    sound.disabled = true;
  }
});

controls.addEventListener('keydown', (event) => {
  if (event.altKey || event.metaKey || event.ctrlKey) return;
  switch (event.key) {
    case 'ArrowLeft': step(-1); break;
    case 'ArrowRight': step(1); break;
    case 'Home': step(-current); break;
    case 'End': step(stations.length - 1 - current); break;
    default: return;
  }
  event.preventDefault();
});

new IntersectionObserver((entries) => {
  inView = entries[entries.length - 1].isIntersecting;
  schedule();
}).observe(press);
media.addEventListener('change', () => {
  window.clearTimeout(hover);
  previewing = false;
  stopPrint();
  schedule();
});
document.addEventListener('visibilitychange', schedule);
schedule();
controls.hidden = false;
press.querySelector<HTMLElement>('.press-help')!.hidden = false;
press.toggleAttribute('data-ready', true);
