// Link between the editor engine (src/editor) and the Svelte components.
// The editor engine (src/editor) runs first and sets up window.weft: its helpers (api, toast, clock) and live data it receives
// over SSE. It fires an event on window.weft.events when data changes; this module mirrors that into rune state.
// Access is resolved via Proxy / weft:ready so chunk evaluation order can never crash startup.
import { flushSync } from "svelte";

type WeftBridge = typeof window.weft;

const EMPTY_HISTORY: WeftBridge["history"] = { entries: [], cursor: -1, limit: 60, checkpoints: [] };

export const live = $state({ history: window.weft?.history ?? EMPTY_HISTORY });

let boundWeft: WeftBridge | undefined;
function bindWeft(w: WeftBridge | undefined) {
  if (!w || boundWeft === w) return;
  boundWeft = w;
  live.history = w.history;
  w.events.addEventListener("history", () => {
    live.history = w.history;
    flushSync();
  });
}

bindWeft(window.weft);
window.addEventListener("weft:ready", () => bindWeft(window.weft));

// The editor engine (src/editor) itself, for components that call into it (command palette entries, comment threads, …).
export const weft: WeftBridge = new Proxy({} as WeftBridge, {
  get(_target, prop) {
    const w = window.weft as unknown as Record<PropertyKey, unknown> | undefined;
    if (!w) return undefined;
    const val = Reflect.get(w, prop, w);
    return typeof val === "function" ? val.bind(w) : val;
  },
  set(_target, prop, value) {
    const w = window.weft as unknown as Record<PropertyKey, unknown> | undefined;
    if (!w) return false;
    return Reflect.set(w, prop, value, w);
  },
});

export const api: WeftBridge["api"] = (...args) => window.weft.api(...args);
export const toast: WeftBridge["toast"] = (...args) => window.weft.toast(...args);
export const clock = (iso: string) => window.weft.clock(iso);
export const stamp = (iso: string) => window.weft.stamp(iso);
export const fullStamp = (iso: string) => window.weft.fullStamp(iso);
