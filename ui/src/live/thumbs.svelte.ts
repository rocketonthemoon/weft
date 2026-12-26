import { SvelteMap } from "svelte/reactivity";
import Work from "./thumbs.worker.ts?worker";

/** Small pictures by the address of the whole one, which has the file's version in it. src is that address itself if there is no small one. */
export const thumbs = new SvelteMap<string, { src: string; size: string }>();
const MOST = 3000; // the oldest go then
const asked = new Set<string>();
let work: Worker | undefined;
let rest = 0;

/** It holds on to the memory of the large pictures for long, so it goes when there is nothing to do. */
function idle() {
  clearTimeout(rest);
  if (!asked.size) rest = window.setTimeout(() => { work?.terminate(); work = undefined; }, 2000);
}

function begin() {
  const w = new Work();
  w.onmessage = ({ data }: MessageEvent<{ from: string; width?: number; height?: number; small?: Blob }>) => {
    asked.delete(data.from);
    idle();
    if (thumbs.has(data.from)) return;
    thumbs.set(data.from, { src: data.small ? URL.createObjectURL(data.small) : data.from, size: data.width ? `${data.width} × ${data.height}` : "" });
    if (thumbs.size <= MOST) return;
    const [old, was] = thumbs.entries().next().value!;
    if (was.src !== old) URL.revokeObjectURL(was.src);
    thumbs.delete(old);
  };
  return w;
}
function ask(from: string) {
  if (thumbs.has(from) || asked.has(from)) return;
  asked.add(from);
  clearTimeout(rest);
  (work ??= begin()).postMessage({ from });
}
function drop(from: string) { if (asked.delete(from)) { work?.postMessage({ drop: from }); idle(); } }

/** For a row: its picture is made when it comes near, and not any more if it leaves before its turn. */
export function near(node: HTMLElement, from: string) {
  let here = false;
  const see = new IntersectionObserver((l) => { here = l.at(-1)!.isIntersecting; if (here) ask(from); else drop(from); }, { scrollMargin: "300px" } as IntersectionObserverInit);
  see.observe(node);
  return {
    update(now: string) { if (now === from) return; drop(from); from = now; if (here) ask(from); },
    destroy() { see.disconnect(); drop(from); },
  };
}
