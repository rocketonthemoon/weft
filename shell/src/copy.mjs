// Runs in a page that nobody sees, and turns what is on it into plain code.

/** Shared by the two below; it is sent along with each. */
export function tools(texts) {
  /** The style sheets of the page in their order, also those that the page itself may not read. */
  const sheets = () => {
    const out = [];
    for (const s of [...document.styleSheets, ...document.adoptedStyleSheets]) {
      if (s.disabled) continue;
      let rules;
      try {
        rules = s.cssRules;
      } catch {
        const copy = new CSSStyleSheet();
        copy.replaceSync(texts[s.href] ?? "");
        rules = copy.cssRules;
      }
      out.push({ sheet: s, rules, base: s.href || document.baseURI, media: s.media.mediaText });
    }
    return out;
  };
  const absolute = (url, base) => {
    try {
      return new URL(url, base).href;
    } catch {
      return url;
    }
  };
  const urls = (css, fn) => css.replace(/url\(\s*(?:"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'|([^)"'\s]*))\s*\)/g, (all, a, b, c) => {
    const u = a ?? b ?? c;
    return !u || /^(data:|#|blob:|about:)/i.test(u) ? all : `url("${fn(u)}")`;
  });
  const overlays = "nextjs-portal, vite-error-overlay, astro-dev-toolbar, nuxt-devtools-frame, [data-nextjs-toast], #webpack-dev-server-client-overlay";
  return { sheets, absolute, urls, overlays };
}

/** One element as HTML or JSX with the styles that it uses. What still looks different on its own is written on the element. */
export async function element(kit, place, wants) {
  const { sheets, absolute, urls } = kit;
  let root = document.documentElement;
  for (const i of place) root = root?.children[i];
  if (!root || root.localName !== wants) return null;
  const all = [root, ...root.querySelectorAll("*")];
  if (all.length > 1500) return { no: "This has more than 1500 elements. Choose a smaller part of the page." };
  const here = (u, base) => {
    const full = absolute(u, base);
    return full.startsWith(`${location.origin}/`) ? full.slice(location.origin.length) : full;
  };

  // The rules that style something in here. A state such as :hover counts as if it were there.
  const split = (list) => {
    const out = [];
    let depth = 0;
    let from = 0;
    for (let i = 0; i < list.length; i++) {
      if ("([".includes(list[i])) depth++;
      else if (")]".includes(list[i])) depth--;
      else if (list[i] === "," && !depth) out.push(list.slice(from, i)), (from = i + 1);
    }
    return [...out, list.slice(from)].map((s) => s.trim());
  };
  const state = String.raw`(?:::[\w-]+(?:\([^)]*\))?|:(?:before|after|first-line|first-letter|hover|focus|focus-visible|focus-within|active|visited|link|target)(?![\w-]))`;
  const still = (s) => s.replace(new RegExp(`(^|[\\s>+~(,])${state}+`, "g"), "$1*").replace(new RegExp(state, "g"), "");
  // "main > .card b" finds nothing where there is no main. Then ".card b" does, if it means the same elements.
  const lone = document.createDocumentFragment();
  lone.append(root.cloneNode(true));
  const [there, apart] = [all, [lone.firstElementChild, ...lone.firstElementChild.querySelectorAll("*")]];
  const which = (list, s) => list.map((e, i) => (e.matches(s) ? i : -1)).filter((i) => i >= 0).join();
  const alike = (selector) => {
    try {
      const want = which(there, still(selector));
      if (!want) return "";
      const steps = [0];
      let depth = 0;
      for (let i = 0; i < selector.length; i++) {
        if ("([".includes(selector[i])) depth++;
        else if (")]".includes(selector[i])) depth--;
        else if (!depth && /[\s>+~]/.test(selector[i]) && !/[\s>+~]/.test(selector[i + 1] ?? " ")) steps.push(i + 1);
      }
      return steps.map((i) => selector.slice(i)).find((s) => which(apart, still(s)) === want) ?? selector;
    } catch {
      return "";
    }
  };
  const moves = [];
  const faces = [];
  const indent = (s) => s.split("\n").map((l) => (l ? `  ${l}` : l)).join("\n");
  const pretty = (selector, css) => {
    const body = css.slice(css.indexOf("{") + 1, css.lastIndexOf("}")).trim();
    const parts = [];
    let depth = 0;
    let quote = "";
    let from = 0;
    for (let i = 0; i < body.length; i++) {
      const c = body[i];
      if (quote) c === quote && body[i - 1] !== "\\" && (quote = "");
      else if (c === '"' || c === "'") quote = c;
      else if (c === "(") depth++;
      else if (c === ")") depth--;
      else if (c === ";" && !depth) parts.push(body.slice(from, i + 1).trim()), (from = i + 1);
    }
    if (body.slice(from).trim()) parts.push(`${body.slice(from).trim()};`);
    return parts.length ? `${selector} {\n${parts.map((p) => `  ${p}`).join("\n")}\n}` : "";
  };
  const keep = (rules, base) => {
    const out = [];
    for (const r of rules) {
      if (r instanceof CSSStyleRule) {
        const list = [...new Set(split(r.selectorText).map(alike))].filter(Boolean);
        if (list.length) out.push(urls(r.cssRules?.length ? r.cssText : pretty(list.join(", "), r.cssText), (u) => here(u, base)));
      } else if (r instanceof CSSKeyframesRule) moves.push({ name: r.name, text: urls(r.cssText, (u) => here(u, base)) });
      else if (r instanceof CSSFontFaceRule) faces.push({ name: r.style.getPropertyValue("font-family").replace(/["']/g, ""), text: urls(r.cssText, (u) => here(u, base)) });
      else if (r instanceof CSSImportRule) {
        let inner = [];
        try {
          inner = r.styleSheet ? keep(r.styleSheet.cssRules, r.styleSheet.href ?? base) : [];
        } catch {
          // from another site, which keeps it to itself; the comparison below makes up for it
        }
        if (inner.length && r.media.mediaText) out.push(`@media ${r.media.mediaText} {\n${indent(inner.join("\n"))}\n}`);
        else if (inner.length && r.layerName) out.push(`@layer ${r.layerName} {\n${indent(inner.join("\n"))}\n}`);
        else out.push(...inner);
      } else if (r.cssRules) {
        const inner = keep(r.cssRules, base);
        if (inner.length) out.push(`${r.cssText.slice(0, r.cssText.indexOf("{")).trim()} {\n${indent(inner.join("\n"))}\n}`);
      } else if (/^@layer/.test(r.cssText)) out.push(r.cssText);
    }
    return out.filter(Boolean);
  };
  let rules = sheets().flatMap((s) => {
    const inner = keep(s.rules, s.base);
    return inner.length && s.media && s.media !== "all" ? [`@media ${s.media} {\n${indent(inner.join("\n"))}\n}`] : inner;
  });
  const text = rules.join("\n") + all.map((e) => e.getAttribute("style") ?? "").join("\n");
  rules = [...moves.filter((m) => new RegExp(`animation[^;]*${m.name.replace(/[^\w-]/g, "\\$&")}`).test(text)).map((m) => m.text), ...rules];
  const families = new Set(all.flatMap((e) => getComputedStyle(e).fontFamily.split(",").map((f) => f.trim().replace(/["']/g, ""))));
  rules = [...faces.filter((f) => families.has(f.name)).map((f) => f.text), ...rules];
  const names = new Set();
  const need = (t) => {
    for (const [, n] of t.matchAll(/var\(\s*(--[\w-]+)/g)) {
      if (names.has(n)) continue;
      names.add(n);
      for (const s of [document.documentElement, root]) need(s.computedStyleMap?.().get(n)?.toString() ?? "");
    }
  };
  need(rules.join("\n") + text);
  const own = getComputedStyle(root);
  const vars = [...names].map((n) => [n, own.getPropertyValue(n).trim()]).filter(([, v]) => v);
  if (vars.length) rules.unshift(`:root {\n${vars.map(([n, v]) => `  ${n}: ${v};`).join("\n")}\n}`);
  const css = rules.join("\n\n");

  // The element without what only works in the app.
  const copy = root.cloneNode(true);
  for (const e of copy.querySelectorAll("script, noscript, template, nextjs-portal")) e.remove();
  const missing = new Set();
  const parts = [copy, ...copy.querySelectorAll("*")];
  for (const e of parts) {
    for (const a of [...e.attributes]) {
      if (/^on/i.test(a.name) || a.name === "nonce" || (a.name === "style" && !a.value.trim())) e.removeAttribute(a.name);
      else if (/^(src|href|poster|action|xlink:href)$/.test(a.name)) {
        if (a.value.startsWith("#")) missing.add(a.value.slice(1));
        else if (!/^(data|blob|mailto|tel|javascript):/i.test(a.value) && e.localName !== "a") e.setAttribute(a.name, here(a.value, document.baseURI));
      }
      for (const [, id] of a.value.matchAll(/url\(["']?#([^"')]+)/g)) missing.add(id);
    }
  }
  const lent = [...missing].filter((id) => !copy.querySelector(`#${CSS.escape(id)}`)).map((id) => document.getElementById(id)).filter((e) => e instanceof SVGElement && !root.contains(e));
  if (lent.length) {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", copy instanceof SVGElement ? "defs" : "svg");
    if (!(copy instanceof SVGElement)) for (const [k, v] of [["width", "0"], ["height", "0"], ["style", "position: absolute"], ["aria-hidden", "true"]]) svg.setAttribute(k, v);
    for (const e of lent) svg.append(e.cloneNode(true));
    copy.append(svg);
  }

  // Shows the copy by itself, as wide as it was, and writes down what looks different.
  const around = root.parentElement ? getComputedStyle(root.parentElement) : own;
  const room = root.parentElement ? root.parentElement.clientWidth - parseFloat(around.paddingLeft) - parseFloat(around.paddingRight) : innerWidth;
  const f = document.createElement("iframe");
  f.style.cssText = `position:fixed;left:-20000px;top:0;border:0;width:${innerWidth}px;height:${innerHeight}px`;
  document.documentElement.append(f);
  const d = f.contentDocument;
  d.open();
  d.write(`<!doctype html><base href="${document.baseURI}"><style></style><body style="margin:0">`);
  d.close();
  d.querySelector("style").textContent = css;
  d.body.style.width = `${room}px`;
  const alone = d.importNode(copy, true);
  d.body.append(alone);
  await Promise.all([d.fonts.ready, ...[...d.images].map((i) => i.decode().catch(() => {}))]);
  const skip = /(^|-)(block|inline)(-|$)|^(width|height|perspective-origin|transform-origin|-webkit-locale|animation.*|transition.*|-webkit-user-modify|app-region|zoom|d)$/;
  const near = (a, b) => {
    if (a === b) return true;
    const n = /-?\d*\.?\d+/g;
    const [x, y] = [a.match(n) ?? [], b.match(n) ?? []];
    return x.length > 0 && x.length === y.length && a.replace(n, "") === b.replace(n, "") && x.every((v, i) => Math.abs(v - y[i]) <= 0.5);
  };
  const pairs = (a, b, out = []) => {
    out.push([a, b]);
    const kids = [...a.children].filter((c) => !c.matches("script, noscript, template, nextjs-portal"));
    kids.forEach((c, i) => b.children[i] && pairs(c, b.children[i], out));
    return out;
  };
  const both = pairs(root, alone);
  const write = (was, now, names) => {
    const s = getComputedStyle(was);
    const t = f.contentWindow.getComputedStyle(now);
    // First what others follow from.
    for (const p of names ?? ["color", "font-family", "font-size", "font-weight", "line-height", ...s]) {
      if ((!names && (skip.test(p) || p.startsWith("--"))) || near(s.getPropertyValue(p), t.getPropertyValue(p))) continue;
      if (/^(top|left|right|bottom)$/.test(p) && s.position !== "relative" && s.position !== "absolute") continue;
      if (now === alone && /^margin/.test(p)) continue;
      if (/^border-.*(color|style)$/.test(p) && s.getPropertyValue(p.replace(/(color|style)$/, "width")) === "0px") continue; // nothing to see
      const v = s.getPropertyValue(p);
      const ratio = p === "line-height" && parseFloat(v) / parseFloat(s.fontSize);
      now.style.setProperty(p, ratio ? String(Math.round(ratio * 1000) / 1000) : v);
    }
  };
  for (const [was, now] of both) write(was, now);
  for (const [was, now] of both) if (getComputedStyle(was).display !== "inline" && !(was instanceof SVGElement && !(was instanceof SVGSVGElement))) write(was, now, ["width", "height"]);

  // Writes it down. Lines are broken only where that changes nothing.
  const empty = /^(area|base|br|col|embed|hr|img|input|link|meta|source|track|wbr)$/;
  const print = (e, jsx, depth) => {
    const pad = "  ".repeat(depth);
    const quote = (v) => v.replace(/&/g, "&amp;").replace(/"/g, "&quot;");
    const camel = (n) => n.replace(/[-:](\w)/g, (_, c) => c.toUpperCase());
    const attrs = [...e.attributes].map((a) => {
      if (!jsx) return a.value === "" && a.name !== "alt" && a.name !== "value" ? ` ${a.name}` : ` ${a.name}="${quote(a.value)}"`;
      if (a.name === "style") return ` style={{ ${[...e.style].length ? a.value.match(/(?:[^;(]|\([^)]*\))+/g).map((x) => x.trim()).filter(Boolean).map((x) => {
        const k = x.slice(0, x.indexOf(":")).trim();
        return `${k.startsWith("--") ? JSON.stringify(k) : camel(k.replace(/^-ms-/, "ms-"))}: ${JSON.stringify(x.slice(x.indexOf(":") + 1).trim())}`;
      }).join(", ") : ""} }}`;
      const names = { class: "className", for: "htmlFor", tabindex: "tabIndex", readonly: "readOnly", maxlength: "maxLength", minlength: "minLength", colspan: "colSpan", rowspan: "rowSpan", srcset: "srcSet", crossorigin: "crossOrigin", autocomplete: "autoComplete", autofocus: "autoFocus", autoplay: "autoPlay", playsinline: "playsInline", novalidate: "noValidate", datetime: "dateTime", enctype: "encType", inputmode: "inputMode", contenteditable: "contentEditable", spellcheck: "spellCheck", fetchpriority: "fetchPriority", referrerpolicy: "referrerPolicy", usemap: "useMap", allowfullscreen: "allowFullScreen", ...(/^(input|textarea)$/.test(e.localName) ? { value: "defaultValue", checked: "defaultChecked" } : {}) };
      const n = Object.hasOwn(names, a.name) ? names[a.name] : /^(aria|data)-/.test(a.name) ? a.name : camel(a.name);
      if (a.value === "" && /^(disabled|checked|defaultChecked|required|readOnly|multiple|selected|hidden|open|autoFocus|autoPlay|controls|loop|muted|playsInline|noValidate|allowFullScreen|inert)$/.test(n)) return ` ${n}`;
      return /["\\\n{}]/.test(a.value) ? ` ${n}={${JSON.stringify(a.value)}}` : ` ${n}="${a.value.replace(/&/g, "&amp;")}"`;
    }).join("");
    const kids = [...e.childNodes].filter((n) => n.nodeType === 1 || n.nodeType === 3);
    if (empty.test(e.localName) || (jsx && !kids.length)) return `<${e.tagName.includes("-") || e instanceof f.contentWindow.SVGElement ? e.tagName : e.localName}${attrs}${jsx ? " /" : ""}>`;
    const tag = e.localName;
    const pre = /^pre/.test(f.contentWindow.getComputedStyle(e).whiteSpace) || tag === "textarea";
    const say = (t) => {
      if (jsx) return pre && /[\n{}<>]| {2}/.test(t) ? `{${JSON.stringify(t)}}` : t.replace(/\s+/g, " ").replace(/&/g, "&amp;").replace(/[{}<>]/g, (c) => `{"${c}"}`);
      const s = t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/\u00a0/g, "&nbsp;");
      return pre ? s : s.replace(/[ \t\r\n]+/g, " ");
    };
    const items = kids.filter((n) => n.nodeType === 1 || n.data.trim());
    const shows = f.contentWindow.getComputedStyle(e).display;
    const free = !pre && items.length > 0 && items.every((n) => n.nodeType === 1) && (/flex|grid/.test(shows) || e instanceof f.contentWindow.SVGElement || items.every((n) => !/^inline|contents/.test(f.contentWindow.getComputedStyle(n).display)));
    if (free) return `<${tag}${attrs}>\n${items.map((n) => `${pad}  ${print(n, jsx, depth + 1)}`).join("\n")}\n${pad}</${tag}>`;
    return `<${tag}${attrs}>${kids.map((n) => (n.nodeType === 1 ? print(n, jsx, depth) : say(n.data))).join("")}</${tag}>`;
  };
  const word = (root.classList[0] ?? root.id ?? "").replace(/^[^a-z]+/i, "").split(/[^a-z0-9]+/i).filter(Boolean).slice(0, 3).map((w) => w[0].toUpperCase() + w.slice(1)).join("") || root.localName[0].toUpperCase() + root.localName.slice(1);
  const result = { name: word, html: `${print(alone, false, 0)}\n`, jsx: `export function ${word}() {\n  return (\n    ${print(alone, true, 2)}\n  );\n}\n`, css: `${css}\n`, width: Math.round(room) };
  f.remove();
  return result;
}

/** The whole page without its scripts. Every address in it is a number between two \u0001; the list says which. */
export function page(kit) {
  const { sheets, absolute, urls, overlays } = kit;
  const list = [];
  const mark = (url, kind, base = document.baseURI) => {
    if (!url || /^(data:|blob:|#|about:|mailto:|tel:|javascript:)/i.test(url)) return url;
    list.push({ url: absolute(url, base), kind });
    return `\u0001${list.length - 1}\u0001`;
  };
  // A sheet that a script filled has no text; its rules have.
  const filled = new Map();
  for (const s of sheets()) {
    const el = s.sheet.ownerNode;
    if (el?.localName === "link") continue;
    const probe = new CSSStyleSheet();
    probe.replaceSync(el?.textContent ?? "");
    const css = el && probe.cssRules.length >= s.rules.length ? el.textContent : [...s.rules].map((r) => r.cssText).join("\n");
    filled.set(el ?? s.sheet, { css: urls(css, (u) => mark(u, "file", s.base)), media: s.media });
  }
  const all = [...document.querySelectorAll("style, canvas, input, textarea, option")];
  all.forEach((e, i) => e.setAttribute("data-weft-n", i));
  const copy = document.documentElement.cloneNode(true);
  for (const e of all) e.removeAttribute("data-weft-n");
  for (const e of copy.querySelectorAll("[data-weft-n]")) {
    const was = all[e.getAttribute("data-weft-n")];
    e.removeAttribute("data-weft-n");
    if (e.localName === "style") {
      if (filled.has(was)) e.textContent = filled.get(was).css;
    } else if (e.localName === "canvas") {
      try {
        const img = document.createElement("img");
        for (const a of e.attributes) img.setAttribute(a.name, a.value);
        img.src = was.toDataURL();
        e.replaceWith(img);
      } catch {
        // drawn with pictures of another site
      }
    } else if (e.localName === "option") e.toggleAttribute("selected", was.selected);
    else if (e.localName === "textarea") e.textContent = was.value;
    else if (/^(checkbox|radio)$/.test(e.type)) e.toggleAttribute("checked", was.checked);
    else if (!/^(password|file|hidden)$/.test(e.type) && was.value) e.setAttribute("value", was.value);
  }
  for (const e of copy.querySelectorAll(`script, noscript, base, meta[http-equiv], link[rel~="preload"], link[rel~="modulepreload"], link[rel~="prefetch"], link[rel~="preconnect"], link[rel~="dns-prefetch"], link[rel~="manifest"], ${overlays}`)) e.remove();
  for (const e of copy.querySelectorAll('input[type="hidden"], input[type="password"]')) e.removeAttribute("value"); // may hold a secret of the sign-in
  for (const e of copy.querySelectorAll("*")) {
    for (const a of [...e.attributes]) {
      if (/^on/i.test(a.name) || /^(nonce|integrity|crossorigin)$/.test(a.name)) e.removeAttribute(a.name);
      else if (a.name === "srcset" || a.name === "imagesrcset") e.setAttribute(a.name, a.value.split(/,\s+/).map((p) => { const [u, ...size] = p.trim().split(/\s+/); return [mark(u, "file"), ...size].join(" "); }).join(", "));
      else if (a.name === "style") e.setAttribute("style", urls(a.value, (u) => mark(u, "file")));
      else if (a.name === "href" && /^(a|area)$/.test(e.localName)) e.setAttribute("href", mark(a.value, "page"));
      else if (/^(href|xlink:href)$/.test(a.name)) e.setAttribute(a.name, mark(a.value, e.localName === "link" ? (/stylesheet/i.test(e.rel) ? "style" : /icon/i.test(e.rel) ? "file" : "page") : "file"));
      else if (a.name === "src" || a.name === "poster") e.setAttribute(a.name, mark(a.value, e.localName === "iframe" ? "page" : "file"));
      else if (a.name === "action" || a.name === "formaction") e.setAttribute(a.name, mark(a.value, "page"));
    }
    if (e.localName === "img") e.removeAttribute("loading");
  }
  for (const s of document.adoptedStyleSheets) {
    const style = document.createElement("style");
    style.textContent = filled.get(s)?.css ?? "";
    (copy.querySelector("head") ?? copy).append(style);
  }
  let charset = copy.querySelector("meta[charset]");
  if (!charset) {
    charset = document.createElement("meta");
    copy.querySelector("head")?.prepend(charset);
  }
  charset.setAttribute("charset", "utf-8");
  return { html: `<!doctype html>\n${copy.outerHTML}\n`, list };
}
