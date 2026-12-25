// Runs in the page before its own scripts, for a film. The page's time stands still and goes on only frame by frame,
// so that every picture is right, however long it takes to make.
export function clock() {
  if (window !== window.top) return; // frames inside the page keep the real time
  const began = performance.timeOrigin;
  let now = 0;
  let filming = false;

  const RealDate = Date;
  const today = () => Math.floor(began + now);
  window.Date = new Proxy(RealDate, {
    construct: (D, args, as) => Reflect.construct(D, args.length ? args : [today()], as),
    apply: () => new RealDate(today()).toString(),
    get: (D, key) => (key === "now" ? today : Reflect.get(D, key)),
  });
  performance.now = () => now;

  const timers = new Map();
  let next = 1;
  let early = 200; // what a page needs to start must not wait for the film; but nothing may run for ever
  const real = { setTimeout: window.setTimeout.bind(window), raf: window.requestAnimationFrame.bind(window) };
  const run = (fn, args) => {
    try {
      if (typeof fn === "function") fn.apply(window, args);
    } catch (e) {
      reportError(e);
    }
  };
  const add = (fn, wait, args, every) => {
    const id = next++;
    wait = Math.max(0, Number(wait) || 0);
    timers.set(id, { at: now + wait, fn, args, every: every ? Math.max(4, wait) : 0 });
    if (!filming && !every && wait <= 50 && early-- > 0) {
      real.setTimeout(() => {
        const t = !filming && timers.get(id);
        if (t) timers.delete(id), run(t.fn, t.args);
      }, wait);
    }
    return id;
  };
  window.setTimeout = (fn, wait, ...args) => add(fn, wait, args, false);
  window.setInterval = (fn, wait, ...args) => add(fn, wait, args, true);
  window.clearTimeout = window.clearInterval = (id) => void timers.delete(Number(id));

  let frames = new Map();
  window.requestAnimationFrame = (fn) => (frames.set(next, fn), next++);
  window.cancelAnimationFrame = (id) => void frames.delete(id);

  // Animations of styles and scripts: stopped, and moved by hand. One that the page stops stays where it is.
  const seen = new WeakMap();
  const stopped = new WeakSet();
  const { pause, play } = Animation.prototype;
  Animation.prototype.pause = function () { stopped.add(this); return pause.call(this); };
  Animation.prototype.play = function () { stopped.delete(this); return play.call(this); };
  const animations = (ms) => {
    for (const a of document.getAnimations()) {
      if (a.timeline !== document.timeline || stopped.has(a)) continue;
      const at = seen.has(a) ? (a.currentTime ?? 0) + ms * a.playbackRate : a.playbackRate < 0 ? a.currentTime : 0;
      const end = Number(a.effect?.getComputedTiming().endTime ?? 0);
      seen.set(a, true);
      if (a.playState === "running") pause.call(a);
      if (a.playbackRate > 0 ? at >= end : at <= 0 && ms) a.finish();
      else a.currentTime = at;
    }
  };
  (function hold() {
    if (filming) return;
    animations(0);
    real.raf(hold);
  })();

  const films = async () => {
    await Promise.all([...document.querySelectorAll("video")].filter((v) => v.duration && (v.autoplay || v.weftPlays)).map((v) => {
      v.weftPlays = true;
      v.pause();
      const at = v.loop ? (now / 1000) % v.duration : Math.min(now / 1000, v.duration);
      if (Math.abs(v.currentTime - at) < 0.001) return null;
      return new Promise((ok) => {
        v.addEventListener("seeked", ok, { once: true });
        real.setTimeout(ok, 1000);
        v.currentTime = at;
      });
    }));
  };

  window.weftStep = async (ms) => {
    filming = true;
    const until = now + ms;
    for (let i = 0; i < 5000; i++) {
      let first;
      for (const [id, t] of timers) if (t.at <= until && (!first || t.at < first[1].at)) first = [id, t];
      if (!first) break;
      const [id, t] = first;
      now = Math.max(now, t.at);
      if (t.every) t.at += t.every;
      else timers.delete(id);
      run(t.fn, t.args);
      await null; // what was promised comes first, as always
    }
    now = until;
    animations(ms);
    const list = frames;
    frames = new Map();
    for (const fn of list.values()) run(fn, [now]);
    animations(0);
    await films();
    return now;
  };
}
