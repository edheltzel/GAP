const outward = { start: 56, turn: 310, feed: 386 };
const homeward = { start: 386, turn: 606, feed: 682 };
const duration = homeward.feed + 72;

export function printMotion(carriage: SVGGElement, sheet: SVGGElement, startTime: number) {
  const home = 'translateX(0)';
  const far = 'translateX(var(--travel))';
  const sweep = 'cubic-bezier(.32,.09,.68,.91)';
  const at = (ms: number, transform: string, easing = 'linear') => ({ offset: ms / duration, transform, easing });
  const start = getComputedStyle(carriage).transform;
  const paper = getComputedStyle(sheet).transform;
  for (const part of [carriage, sheet]) part.getAnimations().forEach(animation => animation.cancel());
  const timing = { duration, fill: 'backwards' } as const;
  const travel = carriage.animate([
    at(0, start), at(outward.start, start, sweep), at(outward.turn, far),
    at(homeward.start, far, sweep), at(homeward.turn, home), at(duration, home),
  ], timing);
  const feed = sheet.animate([
    at(0, paper), at(outward.start, 'translateY(-20px)'),
    at(outward.turn, 'translateY(-20px)', 'steps(5)'), at(outward.feed, 'translateY(-10px)'),
    at(homeward.turn, 'translateY(-10px)', 'steps(5)'), at(homeward.feed, 'translateY(0)'),
    at(duration, 'translateY(0)'),
  ], timing);
  travel.startTime = feed.startTime = startTime;
}

function printerBuffer(context: AudioContext) {
  const rate = context.sampleRate / 1000;
  const radians = 2 * Math.PI / context.sampleRate;
  const buffer = context.createBuffer(1, Math.ceil(duration * rate), context.sampleRate);
  const samples = buffer.getChannelData(0);
  const strike = (ms: number, hz: number, decay: number, level: number) => {
    const start = Math.round(ms * rate);
    const length = Math.round(decay * rate);
    for (let i = 0; i < length; i++) {
      const phase = radians * hz * i;
      const ring = Math.sin(phase) + 0.42 * Math.sin(2.37 * phase) + 0.21 * Math.sin(4.13 * phase);
      const impact = (Math.random() - 0.5) * Math.exp(-8 * i / length);
      samples[start + i] += level * (ring + impact) * Math.exp(-6 * i / length);
    }
  };

  strike(0, 166, 90, 0.125);
  strike(13, 720, 32, 0.065);
  strike(37, 285, 54, 0.086);
  for (const pass of [outward, homeward]) {
    const pitch = pass === outward ? 1 : 1.13;
    let column = 0;
    for (let ms = pass.start; ms < pass.turn; column++) {
      const progress = (ms - pass.start) / (pass.turn - pass.start);
      const speed = pitch * (0.53 + 0.47 * Math.min(1, progress * 6, (1 - progress) * 6));
      if (column % 4 === 0) strike(ms, 281, 24, 0.066);
      if (column % 31 < 26 && column % 7 !== 0) strike(ms, 1150, 6, 0.04 + Math.random() * 0.055);
      ms += (1.14 + Math.random() * 0.13) / speed;
    }
    strike(pass.turn, 142, 88, 0.125);
    for (let tooth = 0; tooth < 5; tooth++) {
      strike(pass.turn + (tooth + 1) * (pass.feed - pass.turn) / 5, 460 - tooth * 37, 33, 0.09);
    }
  }
  strike(homeward.feed, 174, 70, 0.12);
  strike(homeward.feed + 16, 683, 38, 0.045);
  return buffer;
}

export function createPrinterSound() {
  const context = new AudioContext({ latencyHint: 'interactive' });
  const buffer = printerBuffer(context);
  let muted = true;
  let active: { source: AudioBufferSourceNode; volume: GainNode } | undefined;

  function stop() {
    if (!active) return;
    const now = context.currentTime;
    active.volume.gain.setTargetAtTime(0, now, 0.003);
    active.source.stop(now + 0.015);
  }

  function mute() {
    muted = true;
    if (active) stop();
    else void context.suspend();
  }

  function resume() {
    muted = false;
    return context.resume();
  }

  function play() {
    stop();
    if (context.state !== 'running') return performance.now();
    const source = context.createBufferSource();
    const volume = context.createGain();
    source.buffer = buffer;
    volume.gain.value = 0.72;
    const rumble = new BiquadFilterNode(context, { type: 'highpass', frequency: 85 });
    const housing = new BiquadFilterNode(context, { type: 'lowpass', frequency: 4200 });
    source.connect(rumble).connect(housing).connect(volume).connect(context.destination);
    source.onended = () => {
      source.disconnect();
      rumble.disconnect();
      housing.disconnect();
      volume.disconnect();
      if (active?.source !== source) return;
      active = undefined;
      if (muted) void context.suspend();
    };
    active = { source, volume };
    source.start();
    return performance.now() + (context.outputLatency || 0) * 1000;
  }

  return { play, stop, mute, resume };
}
