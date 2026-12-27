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
  const name = (el) => el.tagName.toLowerCase() + (el.id ? `#${el.id}` : "") + [...el.classList].slice(0, 6).map((c) => `.${c}`).join("");
  const path = [];
  for (let el = best; el && el !== document.body && path.length < 4; el = el.parentElement) path.unshift(name(el));
  const same = best.parentElement ? [...best.parentElement.children].filter((c) => c.tagName === best.tagName && c.className === best.className).length : 1;
  const text = (best.innerText ?? "").replace(/\s+/g, " ").trim().slice(0, 300);
  let element = path.join(" > ") || "the whole page";
  if (same > 1) element += ` (one of ${same} alike)`;
  if (text) element += `, with the text "${text}"`;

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
