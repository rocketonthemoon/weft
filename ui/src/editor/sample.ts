// The sample project offered on a first run: two phone screens built like any other design (root CSS variables,
// shared classes, real HTML), so Layers, Theme and Export all have something to show.
import { ed } from "./state.ts";
import { api, toast } from "./core.ts";
import { activateTab } from "./tabs.ts";
import { zoomCmd } from "./view.ts";

const CSS = `:root {
  --color-ink: #16202a;
  --color-ink-soft: #52606d;
  --color-sea: #0b6e6e;
  --color-paper: #f4f1ea;
  --color-surface: #ffffff;
  --space-s: 6px;
  --space-m: 16px;
  --radius-card: 14px;
  --radius-pill: 24px;
}
.card { display: flex; flex-direction: column; gap: var(--space-s); padding: var(--space-m); background: var(--color-surface); border-radius: var(--radius-card); }
.card-title { margin: 0; font-size: 17px; font-weight: 600; color: var(--color-ink); }
.card-meta { margin: 0; font-size: 14px; color: var(--color-ink-soft); }
.button { border: 0; border-radius: var(--radius-pill); padding: 14px 20px; background: var(--color-sea); color: var(--color-surface); font-size: 16px; font-weight: 600; }`;

const title = (text: string) => `<h1 data-name="Title" style="margin:0;font-size:30px;color:var(--color-ink)">${text}</h1>`;
const card = (name: string, meta: string) => `<div class="card" data-name="${name}"><p class="card-title">${name}</p><p class="card-meta">${meta}</p></div>`;

const SCREENS = [
  { name: "Departures", html: [title("Ferries today"), card("Split to Hvar", "08:15, pier 3"), card("Hvar to Vis", "11:40, pier 1"), card("Vis to Split", "17:05, pier 2")].join("") },
  { name: "Ticket", html: [title("Your ticket"), card("Split to Hvar", "Tomorrow, 08:15, pier 3"), card("2 adults, 1 bicycle", "Seats on the upper deck"), `<button class="button" data-name="Show ticket">Show ticket</button>`].join("") },
];

/** The page of project `id` once this window shows it: its state arrives over the event stream after the tab opens. */
async function shownRoot(id: string) {
  for (let i = 0; i < 100; i++) {
    if (ed.S?.id === id) return ed.S.rootId;
    await new Promise((done) => setTimeout(done, 50));
  }
  toast("The sample project didn't open in time. Try again.");
  return "";
}

let creating = false;
/** Creates the sample project and opens it. */
export async function openSampleProject() {
  if (creating) return;
  creating = true;
  try {
    const project = await api("POST", "/api/projects", { name: "Sample: Harbor ferries" });
    if (!project) return;
    await activateTab(project.id);
    // Every request goes to the project this window shows, so go on only if that is the new one.
    const root = await shownRoot(project.id);
    if (!root) return;
    if (!await api("PATCH", "/api/root-css", { css: CSS })) return;
    for (const [i, screen] of SCREENS.entries()) {
      const board = await api("POST", "/api/nodes", {
        parentId: root, tag: "div", name: screen.name,
        styles: { position: "absolute", left: i * 470, top: 0, width: 390, height: 844, display: "flex", flexDirection: "column", gap: "var(--space-m)", padding: "56px 20px", backgroundColor: "var(--color-paper)" },
      });
      if (!board || !await api("POST", "/api/nodes/html", { parentId: board.id, html: screen.html })) return;
    }
    setTimeout(() => zoomCmd("fit"), 150); // once the screens have arrived over the event stream
    toast("Sample ready. Click any layer to edit it.");
  } finally {
    creating = false;
  }
}
