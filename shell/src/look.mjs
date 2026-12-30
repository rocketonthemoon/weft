/**
 * Runs in the app's page: says what is in an area. It has to work alone, because its text is sent there.
 * The component and its file are what frameworks tell in development; often there is nothing.
 */
export function look(area) {
  const right = area.x + area.width;
  const bottom = area.y + area.height;
  const size = (r) => r.width * r.height;
  const inside = (r) => Math.max(0, Math.min(r.right, right) - Math.max(r.left, area.x)) * Math.max(0, Math.min(r.bottom, bottom) - Math.max(r.top, area.y));
  // The element that fits the area best: much of the area is the element, and much of the element is in the area.
  let best = document.body;
  let most = 0;
  for (const el of document.body.querySelectorAll("*")) {
    const r = el.getBoundingClientRect();
    if (!size(r)) continue;
    const both = inside(r);
    const fit = both / (size(r) + area.width * area.height - both);
    if (fit > most) [best, most] = [el, fit];
  }
  const name = (el) => {
    const tag = el.tagName.toLowerCase();
    const id = el.id ? `#${el.id}` : "";
    const cls = [...el.classList].slice(0, 6).map((c) => `.${c}`).join("");
    const attr = !id && el.getAttribute("data-testid") ? `[data-testid="${el.getAttribute("data-testid")}"]`
      : !id && !cls && el.getAttribute("aria-label") ? `[aria-label="${el.getAttribute("aria-label").slice(0, 40)}"]` : "";
    return tag + id + cls + attr;
  };
  const path = [];
  for (let el = best; el && el !== document.body && path.length < 5; el = el.parentElement) path.unshift(name(el));
  const clsOf = (el) => (typeof el.className === "string" ? el.className : el.getAttribute?.("class") ?? "");
  const same = best.parentElement ? [...best.parentElement.children].filter((c) => c.tagName === best.tagName && clsOf(c) === clsOf(best)).length : 1;
  const text = (best.innerText || best.getAttribute?.("aria-label") || "").replace(/\s+/g, " ").trim().slice(0, 300);
  const br = best.getBoundingClientRect();
  const cs = getComputedStyle(best);
  const styleBits = [];
  if (br.width && br.height) styleBits.push(`${Math.round(br.width)}x${Math.round(br.height)}px`);
  if (cs.backgroundColor && cs.backgroundColor !== "rgba(0, 0, 0, 0)" && cs.backgroundColor !== "transparent") styleBits.push(`bg ${cs.backgroundColor}`);
  if (cs.borderRadius && cs.borderRadius !== "0px") styleBits.push(`radius ${cs.borderRadius}`);
  if (cs.color) styleBits.push(`color ${cs.color}`);
  if (cs.fontSize) styleBits.push(`font ${cs.fontSize}`);
  const viewHeading = (() => {
    for (const sel of ["main h1", "h1", '[role="heading"][aria-level="1"]', "main h2"]) {
      const h = document.querySelector(sel);
      if (h && h.checkVisibility?.({ visibilityProperty: true, opacityProperty: true })) {
        const t = (h.innerText ?? "").replace(/\s+/g, " ").trim().slice(0, 80);
        if (t) return t;
      }
    }
    return (document.title || "").trim().slice(0, 80);
  })();
  // More of its context, kept short: where it stands among its siblings, which route and tab are shown, what an svg is
  // painted with, and the style sheet rules that win, with the custom properties they use.
  const extra = [];
  const kin = best.parentElement ? [...best.parentElement.children].filter((c) => c.localName === best.localName) : [];
  if (kin.length > 1) extra.push(`nth-of-type ${kin.indexOf(best) + 1} of ${kin.length}`);
  const route = `${location.hash}${location.search}`.slice(0, 80);
  if (route) extra.push(`route ${route}`);
  const current = best.closest("[aria-current]")?.getAttribute("aria-current");
  if (current && current !== "false") extra.push(`aria-current=${current}`);
  if (best.getAttribute("aria-selected") === "true") extra.push("selected tab");
  const svg = best.localName === "svg" ? best : best.closest("svg") ?? best.querySelector("svg");
  if (svg) {
    const paint = svg.contains(best) ? best : svg.querySelector("path, circle, rect, line, polyline, polygon, ellipse") ?? svg;
    const ps = getComputedStyle(paint);
    extra.push(`svg ${[svg.getAttribute("viewBox") && `viewBox="${svg.getAttribute("viewBox").slice(0, 30)}"`, ps.fill && `fill ${ps.fill.slice(0, 30)}`, ps.stroke && ps.stroke !== "none" && `stroke ${ps.stroke.slice(0, 30)}`].filter(Boolean).join(" ")}`);
  }
  try {
    const splitSel = (selector) => {
      const out = [""];
      let deep = 0;
      let quote = "";
      let esc = false;
      for (const c of String(selector ?? "")) {
        if (esc) { out[out.length - 1] += c; esc = false; continue; }
        if (c === "\\") { out[out.length - 1] += c; esc = true; continue; }
        if (quote) { out[out.length - 1] += c; if (c === quote) quote = ""; continue; }
        if (c === '"' || c === "'") { out[out.length - 1] += c; quote = c; continue; }
        if (c === "(" || c === "[") deep++;
        else if (c === ")" || c === "]") deep = Math.max(0, deep - 1);
        if (c === "," && !deep) out.push("");
        else out[out.length - 1] += c;
      }
      return out.map((s) => s.trim()).filter(Boolean);
    };
    const weight = (sel) => (sel.match(/#[\w-]+/g)?.length ?? 0) * 1e6 + (sel.match(/\.[\w-]+|\[[^\]]*\]|(?<!:):(?!:)[\w-]+/g)?.length ?? 0) * 1e3 + (sel.match(/(?:^|[\s>+~(])[a-z][\w-]*/gi)?.length ?? 0);
    const hits = [];
    let seen = 0;
    const read = (list) => {
      for (const r of list) {
        if (++seen > 4000) return;
        if (r instanceof CSSStyleRule) {
          if (!r.selectorText) continue;
          let w = -1;
          for (const sel of splitSel(r.selectorText)) try { if (best.matches(sel)) w = Math.max(w, weight(sel)); } catch { /* ::before and the like */ }
          if (w >= 0) hits.push({ r, w, order: hits.length });
        } else if (r.cssRules && (!(r instanceof CSSMediaRule) || matchMedia(r.conditionText).matches)) read(r.cssRules);
      }
    };
    for (const sheet of document.styleSheets) try { read(sheet.cssRules); } catch { /* a sheet of another site */ }
    const winners = new Map();
    const tokens = new Map();
    for (const prop of ["color", "background-color", "font-size", "border-radius", "padding", "width"]) {
      let top;
      for (const h of hits) if (h.r.style.getPropertyValue(prop) && (!top || h.w >= top.w)) top = h;
      if (!top) continue;
      winners.set(String(top.r.selectorText ?? "").slice(0, 60), 1);
      for (const [, name] of top.r.style.getPropertyValue(prop).matchAll(/var\((--[\w-]+)/g)) tokens.set(name, getComputedStyle(best).getPropertyValue(name).trim().slice(0, 24));
    }
    if (winners.size) extra.push(`rule ${[...winners.keys()].slice(0, 3).join(" | ")}`);
    if (tokens.size) extra.push(`vars ${[...tokens].slice(0, 6).map(([k, v]) => (v ? `${k}=${v}` : k)).join(" ")}`);
  } catch {
    // a page that does not let its rules be read
  }

  let element = path.join(" > ") || "the whole page";
  if (same > 1) element += ` (one of ${same} alike)`;
  if (styleBits.length) element += ` [${styleBits.join(", ")}]`;
  if (extra.length) element += ` {${extra.join("; ").slice(0, 400)}}`;
  if (text) element += `, with the text "${text}"`;
  if (viewHeading && viewHeading !== text) element += `, in view "${viewHeading}"`;

  let component = "";
  let file = "";
  try {
    for (let el = best; el && !component && !file; el = el.parentElement) {
      const svelte = el.__svelte_meta?.loc;
      if (svelte?.file) file = `${svelte.file}:${svelte.line}`;
      const vue = el.__vueParentComponent?.type;
      if (vue?.__file) file = vue.__file;
      const key = Object.keys(el).find((k) => k.startsWith("__reactFiber$"));
      for (let f = key && el[key]; f && !component; f = f.return) {
        const t = f.type?.render ?? f.type?.type ?? f.type;
        if (typeof t === "function" && /^[A-Z]/.test(t.displayName ?? t.name ?? "")) component = t.displayName ?? t.name;
        if (f.type === "body") break;
      }
    }
  } catch {
    // a framework that keeps this elsewhere
  }
  const place = []; // the way to it from <html>, as in pick.mjs
  for (let el = best; el.parentElement; el = el.parentElement) place.unshift([...el.parentElement.children].indexOf(el));
  return { element, component: String(component), file: String(file), place };
}
