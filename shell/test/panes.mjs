// In a narrow window, such as on a small test machine, weft starts with only the pages. These tests are about what is in the panes.

/** The right pane is open, as if the person had opened it the last time. */
export async function withRightPane(win) {
  await win.waitForSelector("footer"); // it is all there, and does not load any more
  await win.waitForLoadState();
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
