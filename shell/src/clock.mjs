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
  const real = { setTimeout: window.setTimeout.bind(window), fetch: window.fetch.bind(window), raf: window.requestAnimationFrame.bind(window) };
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

  // Pictures that move (GIF, WebP, APNG, AVIF) follow the browser's own time, and nothing in a page can hold them. So each is
  // taken apart, and shows the picture of this moment in its place. One of another site that keeps its data stays as it is.
  const moving = new WeakMap(); // img -> what it is made of
  const open = async (src) => {
    const data = await (await real.fetch(src)).arrayBuffer();
    // By how it begins, as a browser does. What the server calls it can be wrong.
    const head = String.fromCharCode(...new Uint8Array(data, 0, Math.min(12, data.byteLength)));
    const type = /^GIF8/.test(head) ? "image/gif" : /^RIFF[^]{4}WEBP/.test(head) ? "image/webp" : /^\x89PNG/.test(head) ? "image/png" : /^[^]{4}ftypavi[fs]/.test(head) ? "image/avif" : "";
    if (!type || !window.ImageDecoder || !(await ImageDecoder.isTypeSupported(type))) return null;
    const decoder = new ImageDecoder({ data, type });
    await decoder.tracks.ready;
    await decoder.completed;
    const { frameCount: count = 0, repetitionCount: again } = decoder.tracks.selectedTrack ?? {};
    if (count < 2) return decoder.close(), null;
    return { decoder, count, rounds: again + 1, from: now, at: -1, until: 0, round: 0 };
  };
  const show = async (img, m) => {
    let frame;
    while (now - m.from >= m.until - 0.01) {
      if (m.at + 1 === m.count && ++m.round >= m.rounds) break; // it has ended, and its last picture stays
      m.at = (m.at + 1) % m.count;
      frame?.close();
      frame = (await m.decoder.decode({ frameIndex: m.at })).image;
      m.until += Math.max(10, (frame.duration ?? 100_000) / 1000);
    }
    if (!frame) return;
    const canvas = new OffscreenCanvas(frame.displayWidth, frame.displayHeight);
    canvas.getContext("2d").drawImage(frame, 0, 0);
    frame.close();
    const url = URL.createObjectURL(await canvas.convertToBlob());
    const ready = new Image();
    ready.src = url;
    await ready.decode();
    img.style.setProperty("content", `url(${url})`, "important");
    if (m.url) URL.revokeObjectURL(m.url);
    [m.url, m.keep] = [url, ready]; // kept, so that it stays decoded
  };
  window.weftPictures = async () => {
    await Promise.all([...document.images].map(async (img) => {
      if (!img.complete || !img.currentSrc) return;
      let m = moving.get(img);
      if (m?.src !== img.currentSrc) {
        if (m?.url) img.style.removeProperty("content");
        m?.decoder?.close();
        m = { src: img.currentSrc, ...(await open(img.currentSrc).catch(() => null)) };
        moving.set(img, m);
      }
      if (m.decoder) await show(img, m).catch(() => {});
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
    await window.weftPictures();
    return now;
  };
}
