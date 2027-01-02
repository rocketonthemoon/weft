// Choosing an element on a live page and changing its style in the project's code, in the whole window.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, settled, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-design-"));
const project = path.join(tmp, "harbor");
const css = `:root { --brand: #0b655e; --mist: #dfe7e9; }
body { margin: 0; font: 16px/1.5 system-ui, sans-serif; color: #122628; background: #fff; }
header { display: flex; justify-content: space-between; padding: 20px 40px; border-bottom: 1px solid #d5dfe2; }
main { padding: 32px 40px; }
.trip { display: flex; gap: 14px; align-items: center; height: 68px; padding: 0 20px; margin-bottom: 12px; border: 1px solid #d5dfe2; border-radius: 12px; transition: all 0.2s; }
.trip b { font-size: 20px; }
.soft { color: #5b6b6f; }
`;
const files = {
  "package.json": `{"name":"harbor","scripts":{"dev":"node server.mjs"}}`,
  // As many servers do it: one line of the template makes every row, and nothing reloads the page.
  "server.mjs": `import { createServer } from "node:http"; import { appendFileSync, readFileSync } from "node:fs";
const rows = [["08:15 to 09:20", "Fast ferry"], ["11:40 to 13:35", "Car ferry"], ["17:05 to 18:10", "Fast ferry"]];
const s = createServer((q, r) => { appendFileSync("asked.txt", q.url + " " + readFileSync("site.css", "utf8").match(/border-radius: [^;]*/)[0] + "\\n");
  if (q.url === "/site.css") return r.setHeader("content-type", "text/css"), r.end(readFileSync("site.css"));
  if (q.url !== "/") return r.writeHead(404).end();
  r.setHeader("content-type", "text/html; charset=utf-8");
  r.end(readFileSync("views/index.html", "utf8").replace(/{% for t in trips %}(.*?){% endfor %}/s, (_, row) => rows.map(([a, b]) => row.replace("{{ t.time }}", a).replace("{{ t.vessel }}", b)).join(""))); });
s.listen(0, () => console.log("http://localhost:" + s.address().port));
`,
  "site.css": css,
  "views/index.html": `<!doctype html>
<title>Harbor</title>
<link rel="stylesheet" href="/site.css">
<header><strong>Harbor</strong><nav class="soft">Tickets</nav></header>
<main>
  <h1 id="title">Split to Hvar</h1>
  <p class="soft">Friday 14 June, 3 departures</p>
  {% for t in trips %}
  <div class="trip"><b>{{ t.time }}</b><span>{{ t.vessel }}</span></div>
  {% endfor %}
</main>
`,
};
const read = (f) => readFileSync(path.join(project, f), "utf8");
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 100; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last})`);
};
const live = async () => (await win.locator("iframe:not(.old)").first().elementHandle()).contentFrame();
const styled = async (selector, property) => (await live()).evaluate(([q, p]) => getComputedStyle(document.querySelector(q))[p], [selector, property]);
/** Where a place of an element is in the window. */
async function spot(selector, x = 10, y = 10) {
  const r = await (await live()).evaluate((q) => { const b = document.querySelector(q).getBoundingClientRect(); return [b.x, b.y]; }, selector);
  const f = await win.evaluate(() => { const e = document.querySelector("iframe"); const b = e.getBoundingClientRect(); return [b.x, b.y, b.width / e.offsetWidth]; });
  return [f[0] + (r[0] + x) * f[2], f[1] + (r[1] + y) * f[2]];
}
async function choose(selector, line) {
  await win.getByRole("tab", { name: "Design" }).click(); // shown small, a click on a name is only for who is designing
  await win.waitForFunction(() => !document.querySelector(".world.gliding"));
  // A save loads the page again. A name that shows just then goes with the old page, until the mouse moves again, as a person's does.
  await until(async () => {
    await win.mouse.move(...await spot(selector, 14, 14));
    await win.mouse.move(...await spot(selector, 10, 10));
    await win.locator("button.tag").click({ timeout: 1000 });
    return true;
  }, `the name of ${selector} can be clicked`);
  await win.locator(".head").getByText(`index.html:${line}`).waitFor();
}
const set = async (name, value) => {
  const box = win.getByLabel(name, { exact: true });
  await box.fill(value);
  await box.press("Enter");
};
const first = () => win.getByText("1 of 3 on /").waitFor().catch(async (e) => {
  const seen = await win.evaluate(() => [document.querySelector(".head")?.innerText, ...[...document.querySelectorAll("[aria-label=Layers] .row")].map((r) => r.innerText)]);
  throw new Error(`${e.message}\n${JSON.stringify(seen)}`);
});
const saved = () => win.getByText("Saved in code").waitFor();

before(async () => {
  mkdirSync(path.join(project, "views"), { recursive: true });
  for (const [f, text] of Object.entries(files)) writeFileSync(path.join(project, f), text);
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(6000);
  await withRightPane(win);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
  await win.getByRole("tree", { name: "Layers" }).waitFor();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("the name on an element opens its design, and Layers shows it once for all it makes", async () => {
  await choose(".trip", 9);
  await first();
  await win.locator(".row.on", { hasText: "used 3 times" }).waitFor();
  await until(async () => (await win.locator(".same").count()) === 3, "all three are outlined");
  assert.equal(await win.getByLabel("Corners in pixels").inputValue(), "12");
  assert.equal(await (await live()).evaluate(() => document.querySelector(".trip").getAttribute("style")), null);
  await shoot("chosen");
});

test("the name on an element goes away with the pointer, also while a tool lies over the page", async () => {
  const names = () => win.locator(".tag").allInnerTexts();
  await win.getByRole("button", { name: "Show all pages" }).focus();
  await win.mouse.move(...await spot("h1", 14, 14));
  await win.mouse.move(...await spot("h1", 10, 10));
  await win.waitForTimeout(400);
  assert.ok((await names()).includes("Heading"));
  await win.locator(".tools").getByRole("button", { name: "Comment" }).evaluate((b) => b.click());
  const b = await win.locator("footer").first().boundingBox();
  for (let i = 0; i < 5; i++) await win.mouse.move(b.x + 300 + i * 9, b.y + 8);
  await win.keyboard.press("Escape");
  await win.waitForTimeout(600);
  assert.ok(!(await names()).includes("Heading"));
});

test("a name that goes away under the pointer holds up no other name", async () => {
  await win.getByRole("tab", { name: "Design" }).click();
  await win.mouse.move(...await spot("h1", 14, 14));
  await win.mouse.move(...await spot("h1", 10, 10));
  await win.locator("button.tag").hover();
  await win.keyboard.down("Alt");
  await win.locator("button.tag").waitFor({ state: "detached" });
  await win.mouse.move(...await spot("p", 30, 10));
  await win.keyboard.up("Alt");
  await until(async () => {
    await win.mouse.move(...await spot("nav", 14, 14));
    await win.mouse.move(...await spot("nav", 10, 10));
    await win.waitForTimeout(200);
    return (await win.locator("button.tag").allInnerTexts()).includes("Navigation");
  }, "the next name shows");
});

test("a page that loads again under a name the pointer rests on holds up no other name", async () => {
  const over = async (selector) => { await win.mouse.move(...await spot(selector, 14, 14)); await win.mouse.move(...await spot(selector, 10, 10)); };
  await win.getByRole("tab", { name: "Design" }).click();
  await over("h1");
  await win.locator("button.tag", { hasText: "Heading" }).hover();
  await win.evaluate(() => { window.was = document.querySelector("iframe"); document.querySelector('[aria-label="Load / again"]').click(); });
  await win.waitForFunction(() => document.querySelector("iframe") && document.querySelector("iframe") !== window.was);
  await until(async () => (await live()).evaluate(() => document.readyState === "complete" && !!document.querySelector("nav")), "it is there again");
  await win.waitForTimeout(400); // the pointer rests until weft and the page are done
  let seen;
  for (let i = 0; i < 5 && !seen?.includes("Navigation"); i++) {
    await over("h1");
    await over("nav");
    await win.waitForTimeout(250);
    seen = await win.locator(".tag").allInnerTexts();
  }
  assert.ok(seen.includes("Navigation"), `it shows ${seen}`);
});

test("a page that loads again while the pointer is on a name, or right after the click on it", async () => {
  const again = '[aria-label="Load / again"]';
  const names = () => win.locator(".tag").allInnerTexts();
  const over = async (selector) => { await win.mouse.move(...await spot(selector, 14, 14)); await win.mouse.move(...await spot(selector, 10, 10)); };
  await win.getByRole("tab", { name: "Design" }).click();
  let seen;
  await over("nav");
  await over("h1");
  await win.locator("button.tag").hover();
  await win.evaluate((q) => document.querySelector(q).click(), again);
  await until(async () => (await live()).evaluate(() => document.readyState === "complete" && !!document.querySelector("nav")), "it is there again");
  await until(async () => { await over("h1"); await over("nav"); await win.waitForTimeout(200); return (seen = await names()).includes("Navigation"); }, "names show again").catch((e) => assert.fail(`${e.message}: ${seen}`));
  // The click comes as soon as there is a name, before weft has read the page, and the page loads again at once.
  const at = [await spot("nav", 10, 10), await spot("nav", 14, 14)];
  await win.mouse.move(5, 300);
  await win.evaluate((q) => {
    document.querySelector(q).click();
    const old = document.querySelector("iframe");
    window.lost = new Promise((ok) => {
      const look = new MutationObserver(() => {
        const tag = document.querySelector("button.tag");
        if (!tag || document.querySelector("iframe") === old) return;
        look.disconnect();
        tag.click();
        ok(document.querySelector(q).click());
      });
      look.observe(document.body, { childList: true, subtree: true });
    });
  }, again);
  let there = false;
  win.evaluate(() => window.lost).then(() => (there = true));
  // A move over a page that goes away may never be confirmed.
  for (let i = 0; i < 300 && !there; i++) await Promise.race([win.mouse.move(...at[i % 2]), new Promise((r) => setTimeout(r, 100))]);
  assert.ok(there, "a name showed");
  await win.locator(".head").getByText("index.html:4").waitFor();
  await choose(".trip", 9);
  await first();
});

test("a change is saved where the style is written, for all three", async () => {
  await set("Corners in pixels", "24");
  await saved();
  assert.equal(read("site.css"), css.replace("border-radius: 12px", "border-radius: 24px"));
  const seen = () => live().then((f) => f.evaluate(() => { const e = document.querySelector(".trip"); return `${getComputedStyle(e).borderTopLeftRadius} ${e.getAttribute("style")}`; }));
  let last;
  await until(async () => (last = await seen()) === "24px null", "the page shows it from the code").catch((e) => assert.fail(`${e.message}: ${last}\nThe page asked for:\n${read("asked.txt")}`));
  // The page loaded again; the same row is still chosen.
  await until(async () => (await win.locator(".same.one").count()) === 1, "the row is chosen again");
  await first();
  assert.equal(await win.getByText("still shows it as before").count(), 0);
  await shoot("saved");
});

test("a colour of the project is written by its name, inside a longer value too", async () => {
  await win.getByTitle("--brand").last().click();
  await until(() => read("site.css").includes("border: 1px solid var(--brand);"), "the outline's colour is saved");
  await until(async () => (await styled(".trip", "borderTopColor")) === "rgb(11, 101, 94)", "the page shows it");
});

test("Reset takes back all of it", async () => {
  await win.getByRole("button", { name: "Reset" }).click();
  await until(() => read("site.css") === css, "the file is as before");
  await until(async () => (await styled(".trip", "borderRadius")) === "12px", "the page is as before");
});

test("padding, two sides at a time, and a size that nothing sets", async () => {
  await until(async () => (await win.getByLabel("Left, right in pixels").inputValue()) === "20", "left/right padding reset");
  await until(async () => (await win.getByLabel("Top, bottom in pixels").inputValue()) === "0", "top/bottom padding reset");
  // Far down in the panel, a save changes neither what is seen nor where the person is.
  await win.locator(".right .body").evaluate((b) => { b.style.maxHeight = "260px"; });
  const field = win.getByLabel("Left, right in pixels");
  await field.scrollIntoViewIfNeeded();
  await field.fill("16");
  const at = await win.locator(".right .body").evaluate((b) => b.scrollTop);
  assert.ok(at > 0);
  await field.press("Enter");
  await saved();
  assert.equal(read("site.css"), css.replace("padding: 0 20px", "padding: 0 16px"));
  await until(async () => (await styled(".trip", "paddingLeft")) === "16px", "the page shows it");
  await new Promise((r) => setTimeout(r, 800)); // the page loaded again meanwhile
  assert.equal(await win.locator(".right .body").evaluate((b) => b.scrollTop), at);
  assert.equal(await field.evaluate((f) => f === document.activeElement), true);
  await win.locator(".right .body").evaluate((b) => { b.style.maxHeight = ""; });
  const width = win.getByLabel("Width in pixels");
  assert.equal(await width.inputValue(), "");
  assert.match(await width.getAttribute("placeholder"), /^\d+/);
  await shoot("auto");
  await set("Width in pixels", "600");
  await until(() => read("site.css").includes("width: 600px"), "it is fixed");
  await win.getByRole("button", { name: "Width: Auto" }).click();
  await until(() => read("site.css").includes("width: auto"), "it is automatic again");
});

test("changes of several elements are taken back one by one with the keys", async () => {
  await until(async () => (await win.getByLabel("Width in pixels").inputValue()) === "", "the page has it");
  await choose("#title", 6);
  await set("Size in pixels", "40");
  await win.getByText("Not saved, only shown on the page.").or(win.getByText("Saved in code")).first().waitFor();
  await win.getByLabel("Left, right in pixels").focus();
  for (let i = 0; i < 8 && read("site.css") !== css; i++) {
    await win.keyboard.press("ControlOrMeta+z");
    await win.waitForTimeout(700);
  }
  await until(() => read("site.css") === css, "all of them are taken back");
  await win.keyboard.press("ControlOrMeta+Shift+z");
  await until(() => read("site.css") === css.replace("padding: 0 20px", "padding: 0 16px"), "the first one is there again");
  await win.keyboard.press("ControlOrMeta+z");
  await until(() => read("site.css") === css, "the file is as before");
  // One that can't be taken back now can be a moment later.
  await win.keyboard.press("ControlOrMeta+Shift+z");
  await until(() => read("site.css") !== css, "it is there again");
  await win.route("**/live/edit/undo?*", (r) => r.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: "Another program holds that file." }) }), { times: 1 });
  await win.keyboard.press("ControlOrMeta+z");
  await win.getByText("Another program holds that file.").first().waitFor();
  assert.notEqual(read("site.css"), css);
  await win.keyboard.press("ControlOrMeta+z");
  await until(() => read("site.css") === css, "the second time it works");
});

test("what an element says is changed in its field", async () => {
  const html = files["views/index.html"]; // the title is still chosen
  const words = win.getByLabel("Words", { exact: true });
  assert.equal(await words.inputValue(), "Split to Hvar");
  const says = async (q) => (await live()).evaluate((q) => document.querySelector(q).textContent, q);
  await win.locator(".right .head strong").first().click();
  await win.keyboard.press("F2");
  await until(() => words.evaluate((f) => f === document.activeElement), "F2 goes to its words");
  await words.fill("Split to Vis");
  await until(async () => (await says("#title")) === "Split to Vis", "it is shown while it is typed");
  assert.equal(read("views/index.html"), html);
  await words.press("Escape");
  await until(async () => (await says("#title")) === "Split to Hvar", "the old words");
  await words.fill('Tom & "Jo" <3');
  await shoot("words");
  await words.press("Enter");
  await saved();
  assert.equal(read("views/index.html"), html.replace("Split to Hvar", 'Tom &amp; "Jo" &lt;3'));
  await until(async () => (await says("#title")) === 'Tom & "Jo" <3' && (await words.inputValue()) === 'Tom & "Jo" <3', "the page has them");
  await win.getByRole("button", { name: "Undo", exact: true }).click();
  await until(() => read("views/index.html") === html, "the file is as before");
  await until(async () => (await says("#title")) === "Split to Hvar" && (await words.inputValue()) === "Split to Hvar", "and the page");
  // Words that the server puts there.
  await choose(".trip b", 9);
  await win.getByText(/come from data or code/).waitFor();
  await shoot("words-data");
  assert.equal(await win.getByRole("button", { name: "Search in files" }).count(), 1);
});

test("a fill goes away, and a colour can be a name", async () => {
  await choose(".trip", 9);
  const fill = win.locator("section", { hasText: "Fill" }).getByLabel("Colour, as #RRGGBB");
  await fill.fill("tea");
  await fill.press("Enter");
  await win.getByText("Use a colour such as #0B655E.").waitFor();
  assert.equal(await fill.inputValue(), "tea");
  await fill.fill("teal");
  await fill.press("Enter");
  await until(() => /\.trip \{[^}]*#008080/.test(read("site.css")), "it is saved");
  await win.getByRole("button", { name: "No fill" }).click();
  await until(() => /\.trip \{[^}]*transparent/.test(read("site.css")), "it is gone");
  await until(async () => await win.getByRole("button", { name: "Reset" }).count(), "both can be taken back");
  await win.getByRole("button", { name: "Reset" }).click();
  await until(() => read("site.css") === css, "the file is as before");
});

test("a rule that styles other things too asks first", async () => {
  await choose("p.soft", 7);
  await win.getByLabel("Colour, as #RRGGBB", { exact: true }).first().fill("#112233");
  await win.keyboard.press("Enter");
  await win.getByText(/also styles 1 other element/).waitFor();
  assert.equal(read("site.css"), css);
  await until(async () => (await styled("p.soft", "color")) === "rgb(17, 34, 51)", "it is shown, not saved");
  await shoot("asks");
  await win.locator(".same.others").waitFor(); // it is seen which one
  await win.getByRole("button", { name: "Change all" }).click();
  await saved();
  assert.equal(read("site.css"), css.replace("#5b6b6f", "#112233"));
  await win.getByRole("button", { name: "Undo", exact: true }).click();
  await until(() => read("site.css") === css, "the file is as before");
});

test("only one of several goes to the agent as a message that the person sees", async () => {
  await choose(".trip", 9);
  await win.getByRole("radio", { name: /Only this/ }).check();
  await set("Corners in pixels", "30");
  await until(async () => (await styled(".trip", "borderRadius")) === "30px", "the corners are shown");
  await set("Height in pixels", "90");
  await win.getByText(/exception for this one needs the agent/).waitFor();
  await until(async () => (await styled(".trip", "height")) === "90px", "it is shown");
  assert.equal(await styled(".trip:last-child", "height"), "68px");
  await win.getByText("2 changes are only on the page: corners and height.").waitFor();
  assert.equal(await styled(".trip", "borderRadius"), "30px");
  await shoot("two");
  // They wait on their element while another one is looked at.
  await choose("#title", 6);
  await until(async () => (await styled(".trip", "height")) === "68px", "the page is as it is in the code");
  await choose(".trip", 9);
  await until(async () => (await styled(".trip", "height")) === "90px", "they are shown again");
  await win.getByRole("button", { name: "Ask agent" }).click();
  await win.getByRole("button", { name: "Add an agent" }).click(); // so that there is somebody to write to
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill("nobody");
  await win.getByRole("button", { name: "Save", exact: true }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  const text = await win.getByRole("combobox", { name: /^Message/ }).inputValue();
  assert.match(text, /only one box, number 1 of 3/);
  assert.match(text, /- `border-radius` from 12px to 30px\n- `height` from 68px to 90px/);
  assert.equal(read("site.css"), css);
  assert.equal(await win.getByRole("tab", { name: "Agent" }).getAttribute("aria-selected"), "true");
  await until(async () => (await styled(".trip", "height")) === "68px", "the page is as before");
});

test("a click on the page still uses the app, and Escape lets go", async () => {
  await win.locator("header h1").click();
  await win.keyboard.press("Escape");
  await until(async () => (await win.locator(".same.one").count()) === 0, "nothing is chosen");
  await win.mouse.click(...await spot("h1", 10, 14));
  assert.equal(await win.locator(".same.one").count(), 0);
});

test("an element is chosen with the button too, however small the page is", async () => {
  await win.getByRole("tab", { name: "Agent" }).click();
  await win.getByRole("button", { name: "Choose an element" }).click();
  await settled(win);
  const at = await spot("p.soft");
  await win.mouse.move(at[0] + 3, at[1] + 1);
  await win.locator(".tag.fixed").first().waitFor();
  await shoot("choosing");
  await win.mouse.move(...at);
  await win.mouse.click(...at);
  await win.locator(".head").getByText("index.html:7").waitFor();
  assert.equal(await win.getByRole("button", { name: "Choose an element" }).getAttribute("aria-pressed"), "false"); // returns to Use the app after choosing
  assert.equal(await win.locator(".view > .layer").count(), 0);
});

test("with Alt held, the space between two elements stays in sight", async () => {
  await win.locator(".tools").getByRole("button", { name: /^Choose/ }).click();
  await win.mouse.click(...await spot("h1", 14, 14));
  await win.getByRole("tab", { name: "Design", selected: true }).waitFor();
  const space = await (await live()).evaluate(() => Math.round(document.querySelector(".trip").getBoundingClientRect().top - document.querySelector("h1").getBoundingClientRect().bottom));
  await win.mouse.move(...await spot(".trip", 300, 8));
  await win.keyboard.down("Alt");
  await win.mouse.move(...await spot(".trip", 304, 10), { steps: 4 });
  const badge = win.locator(".redlines .badge", { hasText: `${space}px` });
  await badge.first().waitFor({ timeout: 5000 });
  await win.waitForTimeout(900); // the pointer rests, and the lines are there to be read
  await shoot("design-spacing");
  assert.ok(await badge.count(), "the lines stay as long as Alt is held");
  await win.keyboard.up("Alt");
  await win.locator(".redlines").waitFor({ state: "detached" });
});
