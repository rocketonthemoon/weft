// Notices when something does not answer any more. Time that the computer slept does not count.

/**
 * Asks again and again. gone is called once if there was no answer for most milliseconds, and back once it answers again.
 * @param {{ ask: () => Promise<unknown>, gone: () => void, back?: () => void, every?: number, most?: number, now?: () => number }} o
 * @returns {{ stop: () => void, fresh: () => void }} fresh: begin to count anew
 */
export function watch({ ask, gone, back = () => {}, every = 5000, most = 30_000, now = Date.now }) {
  let answered = now();
  let last = answered;
  let waits = false;
  let told = false;
  let round = 0;
  const fresh = () => { round++; waits = told = false; answered = last = now(); };
  const timer = setInterval(() => {
    const t = now();
    if (t - last > 3 * every) { // asleep, or this program was held up itself
      waits = false;
      round++;
      answered = t;
    }
    last = t;
    if (!told && t - answered >= most) {
      told = true;
      gone();
    }
    if (waits) return;
    waits = true;
    const mine = round;
    Promise.resolve().then(ask).then(() => {
      if (mine !== round) return;
      answered = now();
      if (told) back();
      told = false;
    }, () => {}).finally(() => { if (mine === round) waits = false; });
  }, every);
  timer.unref?.();
  return { stop: () => { round++; clearInterval(timer); }, fresh };
}
