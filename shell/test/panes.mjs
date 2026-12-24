// In a narrow window, such as on a small test machine, weft starts with only the pages. These tests are about what is in the panes.

/** The right pane is open, as if the person had opened it the last time. */
export async function withRightPane(win) {
  await win.waitForSelector("footer"); // it is all there, and does not load any more
  await win.waitForLoadState();
  const pane = win.locator("header").getByRole("button", { name: "Agent", exact: true });
  if (await pane.isEnabled()) {
    await win.waitForTimeout(300); // the sizes of the last time have come
    if ((await pane.getAttribute("aria-pressed")) === "false") {
      await pane.click();
      await settled(win); // it may lie over a page
    }
    return;
  }
  // No project is open. Windows gives a window that loaded again no made keys any more, so a test that makes them opens its project first.
  await win.evaluate(async () => {
    const layout = await (await fetch("/live/layout")).json();
    const r = await fetch("/live/layout", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ...layout, rightShut: false, rightSet: true }) });
    if (!r.ok) throw new Error(await r.text());
  });
  await win.reload();
}

/** The terminal is open. weft shuts it by itself once, when the first page is there. */
export async function withTerminal(win) {
  await win.locator("iframe").first().waitFor();
  await win.waitForTimeout(500);
  const pane = win.getByRole("button", { name: "Bottom pane", exact: true });
  if ((await pane.getAttribute("aria-pressed")) === "false") await pane.click();
}

/**
 * Something new lies over the pages of the app, and the mouse can be used on it. Each page is drawn by a process of its own.
 * For a moment, on a slow machine longer, the browser still gives them the clicks. People are never that quick.
 */
export const settled = (win) => win.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(ok, 400)))));

/** Opens the form for an agent of one's own, in the settings. */
export async function ownAgent(win) {
  const button = win.getByRole("button", { name: "Add your own by its command" });
  await button.waitFor();
  await settled(win);
  await button.click();
}

/** Chooses when weft asks before the agent uses it: "Ask always", "Ask for risky" or "Full access". */
export async function access(win, name) {
  await win.getByRole("button", { name: /^What the agent may do in weft/ }).click();
  await win.getByRole("menuitemradio", { name }).click();
  await win.getByRole("button", { name: `What the agent may do in weft: ${name}` }).waitFor();
}
