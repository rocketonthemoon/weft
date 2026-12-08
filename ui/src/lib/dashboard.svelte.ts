// Shared dashboard state for the dashboard components: the editor engine (src/editor) fires "dashboard" whenever the project list,
// search, sort, view or activity change (and only while the dashboard is open).
import { flushSync } from "svelte";
import { weft } from "./bridge.svelte.ts";

export const dash: { m: ReturnType<typeof weft.dashboard> } = $state({ m: { list: [], view: "grid", query: "", recent: [], sessions: [] } });

let boundEvents: EventTarget | undefined;
function bindDashboard() {
  const w = window.weft;
  if (!w || boundEvents === w.events) return;
  boundEvents = w.events;
  w.events.addEventListener("dashboard", () => {
    dash.m = w.dashboard();
    flushSync();
  });
}

bindDashboard();
window.addEventListener("weft:ready", bindDashboard);
