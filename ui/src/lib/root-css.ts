// Root CSS: one project-wide stylesheet that every layer shares. Variables, classes, states (:hover, :focus…),
// @media queries and nesting (&:hover, & .title, &__title, nested @media) are parsed into a flat, ordered rule list:
//   { vars: { "--name": value }, rules: [{ selector, media?, styles: { camelCase | --var: value } }] }
// Browser-side Root CSS engine used by the Svelte canvas and inspector (matches internal/rootcss/ on the Go backend).
export const WeftRootCss = (function () {
  type Rule = { selector: string, media?: string, startingStyle?: boolean, styles: Record<string, string> };
  type KeyframeStep = { offset: string, styles: Record<string, string> };
  type Keyframe = { name: string, media?: string, steps: KeyframeStep[] };
  type PropertyRule = { name: string, syntax: string, inherits: boolean, initialValue?: string };
  type Root = { vars: Record<string, string>, rules: Rule[], keyframes?: Keyframe[], properties?: PropertyRule[] };
  const VAR_NAME_RE = /^--[a-zA-Z][\w-]{0,127}$/;
  const CLASS_NAME_RE = /^[a-zA-Z][\w-]{0,127}$/;
  const KEYFRAME_NAME_RE = /^[a-zA-Z_][\w-]{0,127}$/;
  const TAGS = new Set([
    "div", "section", "header", "footer", "nav", "main", "article", "aside",
    "h1", "h2", "h3", "h4", "h5", "h6", "p", "span", "strong", "em", "small", "label",
    "a", "button", "img", "ul", "ol", "li", "figure", "figcaption", "hr", "br",
    "svg", "g", "path", "circle", "rect", "ellipse", "line", "polyline", "polygon",
  ]);
  const PSEUDO_CLASSES = new Set([
    "hover", "focus", "focus-visible", "focus-within", "active", "visited", "link", "target", "disabled", "enabled",
    "checked", "empty", "first-child", "last-child", "only-child", "first-of-type", "last-of-type", "only-of-type",
  ]);
  const PSEUDO_FUNCS: Record<string, "nth" | "list" | "relative"> = { "nth-child": "nth", "nth-last-child": "nth", "nth-of-type": "nth", "nth-last-of-type": "nth", not: "list", is: "list", where: "list", has: "relative" };
  const PSEUDO_ELEMENTS = new Set(["before", "after", "placeholder", "selection", "marker", "first-letter", "first-line"]);
  const MAX_DEPTH = 8;

  const fail = (message: string): never => {
    const err = ((new Error(message)) as Error & { status?: number });
    err.status = 400;
    throw err;
  };
  const camel = (k: string) => (k.startsWith("--") ? k : k.trim().toLowerCase()
    .replace(/^-(webkit|moz|ms)-/, (_: string, p: string) => `${p === "ms" ? "ms" : p[0].toUpperCase() + p.slice(1)}-`)
    .replace(/-([a-z])/g, (_: string, c: string) => c.toUpperCase()));
  const kebab = (k: string) => (k.startsWith("--") ? k : k.replace(/^(Webkit|Moz|ms)(?=[A-Z])/, (m) => `-${m.toLowerCase()}`).replace(/[A-Z]/g, (m) => `-${m.toLowerCase()}`));

  /** Split on a separator that isn't inside parentheses. */
  function splitTop(s: string, sep: string): string[] {
    const out: string[] = [];
    let depth = 0, start = 0;
    for (let i = 0; i < s.length; i++) {
      if (s[i] === "(") depth++;
      else if (s[i] === ")") depth--;
      else if (s[i] === sep && depth === 0) { out.push(s.slice(start, i)); start = i + 1; }
    }
    out.push(s.slice(start));
    return out;
  }

  function closeParen(s: string, open: number) {
    let depth = 0;
    for (let i = open; i < s.length; i++) {
      if (s[i] === "(") depth++;
      else if (s[i] === ")" && --depth === 0) return i;
    }
    return fail(`Unclosed "(" in selector "${s.slice(0, 60)}"`);
  }

  /**
   * Validate one complex selector and return it in canonical form (single spaces, " > " combinators).
   * Allowed: tags, *, .classes, the pseudo-classes / pseudo-elements above, and the space > + ~ combinators.
   * No ids, attribute selectors or :root (variables go in :root blocks).
   */
  function checkComplex(raw: string, { relative = false }: { relative?: boolean } = {}): string {
    const s = raw.trim();
    if (!s) fail("Empty selector");
    let i = 0, out = "", empty = true, pseudoElement = false;
    const at = (re: RegExp) => { re.lastIndex = i; const m = re.exec(s); if (m) i = re.lastIndex; return m; };
    if (relative) {
      const m = at(/\s*([>+~])\s*/y);
      if (m) out += `${m[1]} `;
    }
    while (i < s.length) {
      let m;
      if ((m = at(/\s*([>+~])\s*|\s+/y))) {
        if (empty || i >= s.length) fail(`Selector "${s}" has a dangling combinator`);
        if (pseudoElement) fail(`Nothing can follow a pseudo-element in "${s}"`);
        out += m[1] ? ` ${m[1]} ` : " ";
        empty = true;
        pseudoElement = false;
        continue;
      }
      if (pseudoElement) fail(`Nothing can follow a pseudo-element in "${s}"`);
      if (empty && (m = at(/\*|[a-zA-Z][a-zA-Z0-9]*/y))) {
        const tag = m[0] === "*" ? "*" : m[0].toLowerCase();
        if (tag !== "*" && !TAGS.has(tag)) fail(`<${tag}> isn't a canvas tag, so "${s}" can never match`);
        out += tag;
      } else if ((m = at(/\.(-?[a-zA-Z_][\w-]*)/y))) {
        if (!CLASS_NAME_RE.test(m[1])) fail(`Class names start with a letter and use letters, digits, - or _: ".${m[1]}"`);
        out += `.${m[1]}`;
      } else if ((m = at(/::([a-zA-Z-]+)/y))) {
        const name = m[1].toLowerCase();
        if (!PSEUDO_ELEMENTS.has(name)) fail(`::${name} isn't supported (use ${[...PSEUDO_ELEMENTS].map((p) => `::${p}`).join(", ")})`);
        out += `::${name}`;
        pseudoElement = true;
      } else if ((m = at(/:([a-zA-Z-]+)/y))) {
        const name = m[1].toLowerCase();
        if (s[i] === "(") {
          const end = closeParen(s, i);
          const inner = s.slice(i + 1, end);
          i = end + 1;
          const kind = PSEUDO_FUNCS[name];
          if (!kind) fail(`:${name}() isn't supported`);
          let norm;
          if (kind === "nth") {
            norm = inner.trim().toLowerCase().replace(/\s+/g, " ");
            if (!/^(odd|even|[+-]?\d*n( ?[+-] ?\d+)?|[+-]?\d+)$/.test(norm)) fail(`Bad :${name}() argument "${inner.trim()}"`);
          } else {
            norm = splitTop(inner, ",").map((p) => checkComplex(p, { relative: kind === "relative" })).join(", ");
          }
          out += `:${name}(${norm})`;
        } else {
          if (name === "root") fail(":root only holds variables: write :root { --name: value; } on its own");
          if (!PSEUDO_CLASSES.has(name)) fail(`:${name} isn't supported (states: ${[...PSEUDO_CLASSES].slice(0, 6).map((p) => `:${p}`).join(", ")}…)`);
          out += `:${name}`;
        }
      } else if (s[i] === "&") {
        fail("& only works inside a rule");
      } else {
        fail(`Unsupported selector syntax near "${s.slice(i, i + 24)}" (ids and attribute selectors aren't supported; use classes)`);
      }
      empty = false;
    }
    if (empty) fail(`Selector "${s}" ends with a combinator`);
    return out;
  }

  const checkSelector = (sel: string) => splitTop(sel, ",").map((p) => checkComplex(p)).join(", ");

  function checkMedia(raw: unknown) {
    const q = String(raw ?? "")
      .trim()
      .replace(/\s+/g, " ")
      .replace(/\(\s+/g, "(")
      .replace(/\s+\)/g, ")")
      .replace(/\s*:\s*/g, ": ");
    if (!q) fail("@media needs a query, e.g. @media (max-width: 640px)");
    if (!/^[\w\s:().,<>=/-]+$/.test(q) || q.includes("</")) fail(`Unsupported characters in @media ${q.slice(0, 40)}`);
    let depth = 0;
    for (const ch of q) { if (ch === "(") depth++; else if (ch === ")" && --depth < 0) break; }
    if (depth !== 0) fail(`Unbalanced parentheses in @media ${q.slice(0, 40)}`);
    return q;
  }

  function combineMedia(outer: string | null, inner: string) {
    if (!outer) return inner;
    if (splitTop(outer, ",").length > 1 || splitTop(inner, ",").length > 1) fail("Nested @media can't use comma lists; write the combined query instead");
    return `${outer} and ${inner}`;
  }

  // Resolve a nested selector list against its parents. & is replaced by each parent (Sass-style &__title and
  // &--primary concatenate); a selector without & is a descendant ("> .icon" keeps its combinator).
  function resolveSelectors(prelude: string, parents: string[] | null) {
    const parts = splitTop(prelude, ",").map((p) => p.trim());
    if (!parents) return parts.map((p) => checkComplex(p));
    const out: string[] = [];
    for (const p of parts) {
      if (!p) fail("Empty selector");
      for (const parent of parents) out.push(checkComplex(p.includes("&") ? p.split("&").join(parent) : `${parent} ${p}`));
    }
    return out;
  }

  const ANIM_NON_NAMES = new Set([
    "none", "infinite", "normal", "reverse", "alternate", "alternate-reverse",
    "forwards", "backwards", "both", "running", "paused",
    "ease", "ease-in", "ease-in-out", "ease-out", "linear", "step-start", "step-end",
    "auto", "inherit", "initial", "unset", "revert", "revert-layer",
    "scroll", "view",
  ]);
  const CANVAS_KEYFRAME_PREFIX = "wk-";
  const isAnimationProp = (prop: string) =>
    prop === "animation" || prop === "animationName" || prop === "WebkitAnimation" || prop === "WebkitAnimationName";

  function checkKeyframeName(raw: string): string {
    let s = raw.trim();
    if (s.length >= 2 && ((s[0] === "\"" && s[s.length - 1] === "\"") || (s[0] === "'" && s[s.length - 1] === "'"))) {
      s = s.slice(1, -1).trim();
    }
    if (!s) fail("@keyframes needs a name, e.g. @keyframes fade-in");
    if (s.startsWith("--") || !KEYFRAME_NAME_RE.test(s)) {
      fail(`Invalid @keyframes name "${s}" (start with a letter or _ and use letters, digits, - or _)`);
    }
    if (ANIM_NON_NAMES.has(s.toLowerCase())) {
      fail(`@keyframes name "${s}" is a reserved CSS keyword`);
    }
    return s;
  }

  function checkKeyframeOffset(raw: string): string {
    const parts = splitTop(raw, ",");
    const out: string[] = [];
    for (const part of parts) {
      const p = part.trim().toLowerCase().replace(/\s+/g, " ");
      if (!p) fail(`Empty keyframe stop in "${raw.trim()}"`);
      if (p === "from" || p === "to") { out.push(p); continue; }
      const pct = /^(\d+(?:\.\d+)?)%$/.exec(p);
      if (pct) {
        const v = Number.parseFloat(pct[1]);
        if (v >= 0 && v <= 100) { out.push(p); continue; }
      }
      const rangePct = /^(entry|exit|entry-crossing|exit-crossing|contain|cover)\s+(\d+(?:\.\d+)?)%$/.exec(p);
      if (rangePct) {
        const v = Number.parseFloat(rangePct[2]);
        if (v >= 0 && v <= 100) { out.push(`${rangePct[1]} ${rangePct[2]}%`); continue; }
      }
      fail(`Bad keyframe stop "${part.trim()}" (use from, to, or 0%–100%)`);
    }
    return out.join(", ");
  }

  function animationNamesIn(prop: string, value: string): string[] {
    if (!isAnimationProp(prop)) return [];
    const names: string[] = [];
    const seen = new Set<string>();
    const add = (tok: string) => {
      if (!tok || ANIM_NON_NAMES.has(tok.toLowerCase())) return;
      if (/^[+-]?(?:\d+\.?\d*|\.\d+)(?:s|ms|%)?$/.test(tok) || !KEYFRAME_NAME_RE.test(tok)) return;
      if (!seen.has(tok)) { seen.add(tok); names.push(tok); }
    };
    for (const layer of splitTop(value, ",")) {
      let s = layer.trim();
      if (!s) continue;
      if (prop === "animationName" || prop === "WebkitAnimationName") {
        if (s.startsWith("var(")) continue;
        if (s.length >= 2 && ((s[0] === "\"" && s[s.length - 1] === "\"") || (s[0] === "'" && s[s.length - 1] === "'"))) {
          s = s.slice(1, -1);
        }
        add(s);
        continue;
      }
      let i = 0;
      while (i < s.length) {
        while (i < s.length && /\s/.test(s[i])) i++;
        if (i >= s.length) break;
        if (s[i] === "\"" || s[i] === "'") {
          const q = s[i];
          let j = i + 1;
          while (j < s.length && s[j] !== q) {
            if (s[j] === "\\" && j + 1 < s.length) { j += 2; continue; }
            j++;
          }
          if (j < s.length) { add(s.slice(i + 1, j)); i = j + 1; continue; }
          break;
        }
        let j = i;
        let paren = 0;
        while (j < s.length) {
          if (s[j] === "(") paren++;
          else if (s[j] === ")" && paren > 0) paren--;
          else if (paren === 0 && /\s/.test(s[j])) break;
          j++;
        }
        const tok = s.slice(i, j);
        if (!tok.includes("(")) add(tok);
        i = j;
      }
    }
    return names;
  }

  function scopeAnimationValue(prop: string, value: string, defined: Set<string>, prefix: string): string {
    if (!defined.size || !isAnimationProp(prop)) return value;
    let out = "";
    let i = 0;
    while (i < value.length) {
      const ch = value[i];
      if (ch === "\"" || ch === "'") {
        const q = ch;
        let j = i + 1;
        while (j < value.length && value[j] !== q) {
          if (value[j] === "\\" && j + 1 < value.length) { j += 2; continue; }
          j++;
        }
        if (j < value.length) {
          const inner = value.slice(i + 1, j);
          out += defined.has(inner) ? `${q}${prefix}${inner}${q}` : value.slice(i, j + 1);
          i = j + 1;
          continue;
        }
      }
      if (ch === "(") {
        let depth = 0;
        let end = -1;
        for (let k = i; k < value.length; k++) {
          if (value[k] === "(") depth++;
          else if (value[k] === ")" && --depth === 0) { end = k; break; }
        }
        if (end >= 0) {
          out += value.slice(i, end + 1);
          i = end + 1;
          continue;
        }
      }
      if (/[a-zA-Z_-]/.test(ch)) {
        const prevIsNum = i > 0 && /[0-9.]/.test(value[i - 1]);
        let j = i + 1;
        while (j < value.length && /[a-zA-Z0-9_-]/.test(value[j])) j++;
        const tok = value.slice(i, j);
        const isFunc = j < value.length && value[j] === "(";
        if (!prevIsNum && !isFunc && !tok.startsWith("--") && defined.has(tok)) out += prefix;
        out += tok;
        i = j;
        continue;
      }
      out += ch;
      i++;
    }
    return out;
  }

  function matchBrace(text: string, open: number) {
    let depth = 0;
    for (let i = open; i < text.length; i++) {
      if (text[i] === "{") depth++;
      else if (text[i] === "}" && --depth === 0) return i;
    }
    return fail(`Missing "}" after "${text.slice(Math.max(0, open - 40), open).trim()}"`);
  }

  function parseBlock(text: string, parents: string[] | null, media: string | null, startingStyle: boolean, out: Root, depth: number) {
    if (depth > MAX_DEPTH) fail(`Nesting is limited to ${MAX_DEPTH} levels`);
    let i = 0;
    let run: [string, string][] = [];
    const flush = () => {
      if (!run.length) return;
      if (!parents) return fail(`"${run[0][0]}: ${run[0][1]}" needs a selector around it`);
      const styles: Record<string, string> = {};
      for (const [k, v] of run) styles[camel(k)] = v;
      out.rules.push({ selector: parents.join(", "), ...(media ? { media } : {}), ...(startingStyle ? { startingStyle: true } : {}), styles });
      run = [];
    };
    while (i < text.length) {
      while (i < text.length && /[\s;]/.test(text[i])) i++;
      if (i >= text.length) break;
      let j = i;
      let quote = "";
      let paren = 0;
      while (j < text.length) {
        const ch = text[j];
        if (quote) {
          if (ch === "\\" && j + 1 < text.length) { j += 2; continue; }
          if (ch === quote) quote = "";
        } else {
          if (ch === "\"" || ch === "'") quote = ch;
          else if (ch === "(") paren++;
          else if (ch === ")") paren = Math.max(0, paren - 1);
          else if (paren === 0 && (ch === "{" || ch === ";" || ch === "}")) break;
        }
        j++;
      }
      if (text[j] === "}") fail(`Unexpected "}" after "${text.slice(i, j).trim().slice(0, 40) || text.slice(Math.max(0, j - 40), j).trim()}"`);
      if (text[j] === "{") {
        const prelude = text.slice(i, j).trim();
        const end = matchBrace(text, j);
        flush();
        nested(prelude, text.slice(j + 1, end), parents, media, startingStyle, out, depth);
        i = end + 1;
        continue;
      }
      const decl = text.slice(i, j).trim();
      i = j + 1;
      // Block-less at-rules (@import, @charset, @font-face without a block, …) aren't declarations; name them plainly.
      if (decl[0] === "@") {
        const rule = decl.split(/[\s(;]/)[0];
        fail(`${rule} isn't supported in the root CSS${/^@import$/i.test(rule) ? " (fonts come from add_font; paste the CSS itself)" : " (only @media, @keyframes, @property, and @starting-style blocks are)"}`);
      }
      const k = decl.indexOf(":");
      if (k < 1) fail(`Bad declaration "${decl.slice(0, 40)}" (expected property: value;)`);
      const prop = decl.slice(0, k).trim(), value = decl.slice(k + 1).trim();
      if (!/^(--[a-zA-Z][\w-]*|-?[a-zA-Z][a-zA-Z-]*)$/.test(prop)) fail(`Bad property name "${prop.slice(0, 40)}"`);
      if (/^null$/i.test(value)) fail(`"${prop}: null" isn't a CSS value (null removes a property only in the update_root_css vars / classes object params; delete the declaration from the text instead)`);
      if (!value) fail(`${prop} has no value`);
      run.push([prop, value]);
    }
    flush();
  }

  function parseKeyframeBody(name: string, media: string | null, body: string): Keyframe {
    const kf: Keyframe = { name, ...(media ? { media } : {}), steps: [] };
    let i = 0;
    while (i < body.length) {
      while (i < body.length && /[\s;]/.test(body[i])) i++;
      if (i >= body.length) break;
      let j = i;
      while (j < body.length && body[j] !== "{" && body[j] !== ";" && body[j] !== "}") j++;
      if (body[j] === "}") fail(`Unexpected "}" inside @keyframes ${name}`);
      if (body[j] !== "{") {
        fail(`@keyframes ${name} needs stop blocks like from { ... } near "${body.slice(i, j).trim().slice(0, 40)}"`);
      }
      const rawOffset = body.slice(i, j).trim();
      if (rawOffset.startsWith("@")) fail(`@keyframes ${name} can't contain @-rules`);
      const offset = checkKeyframeOffset(rawOffset);
      const end = matchBrace(body, j);
      const stepDoc: Root = { vars: {}, rules: [] };
      parseBlock(body.slice(j + 1, end), [":keyframe"], null, false, stepDoc, 1);
      for (const r of stepDoc.rules) {
        if (r.selector !== ":keyframe") fail(`@keyframes ${name} stop ${offset} can't contain nested rules`);
        if (Object.keys(r.styles).length) kf.steps.push({ offset, styles: r.styles });
      }
      i = end + 1;
    }
    return kf;
  }

  function parsePropertyBlock(name: string, body: string): PropertyRule {
    if (!VAR_NAME_RE.test(name)) fail(`@property name must look like --angle: "${name}"`);
    const propDoc: Root = { vars: {}, rules: [] };
    parseBlock(body, [":property"], null, false, propDoc, 1);
    let syntax = "";
    let inherits = false;
    let hasInherits = false;
    let initialValue = "";
    for (const r of propDoc.rules) {
      if (r.selector !== ":property") fail(`@property ${name} can't contain nested rules`);
      for (const [k, v] of Object.entries(r.styles)) {
        if (k === "syntax") {
          if (v.length < 2 || !((v[0] === "\"" && v[v.length - 1] === "\"") || (v[0] === "'" && v[v.length - 1] === "'"))) {
            fail(`@property ${name} syntax must be quoted, e.g. syntax: "<angle>"`);
          }
          const inner = v.slice(1, -1);
          if (inner.includes("</")) fail(`Unsupported syntax in @property ${name}`);
          syntax = `"${inner.replace(/"/g, "\\\"")}"`;
        } else if (k === "inherits") {
          const low = v.trim().toLowerCase();
          if (low === "true") { inherits = true; hasInherits = true; }
          else if (low === "false") { inherits = false; hasInherits = true; }
          else fail(`@property ${name} inherits must be true or false (got "${v}")`);
        } else if (k === "initialValue") {
          initialValue = v;
        } else {
          fail(`Unknown descriptor "${kebab(k)}" in @property ${name} (use syntax, inherits, initial-value)`);
        }
      }
    }
    if (!syntax) fail(`@property ${name} requires a syntax descriptor`);
    if (!hasInherits) fail(`@property ${name} requires an inherits descriptor (true or false)`);
    if (!initialValue && syntax !== "\"*\"") fail(`@property ${name} requires an initial-value descriptor`);
    return { name, syntax, inherits, ...(initialValue ? { initialValue } : {}) };
  }

  function upsertKeyframe(list: Keyframe[], kf: Keyframe) {
    const idx = list.findIndex((x) => x.name === kf.name && (x.media || "") === (kf.media || ""));
    if (idx >= 0) list[idx] = kf;
    else list.push(kf);
  }

  function upsertProperty(list: PropertyRule[], prop: PropertyRule) {
    const idx = list.findIndex((x) => x.name === prop.name);
    if (idx >= 0) list[idx] = prop;
    else list.push(prop);
  }

  function nested(prelude: string, inner: string, parents: string[] | null, media: string | null, startingStyle: boolean, out: Root, depth: number): void {
    if (!prelude) fail("A block needs a selector or @media in front of it");
    if (prelude[0] === "@") {
      const mMedia = /^@media\b([\s\S]*)$/i.exec(prelude);
      if (mMedia) return parseBlock(inner, parents, combineMedia(media, checkMedia(mMedia[1])), startingStyle, out, depth + 1);
      const mKf = /^@(?:-(?:webkit|moz)-)?keyframes\b([\s\S]*)$/i.exec(prelude);
      if (mKf) {
        if (parents || startingStyle) fail("@keyframes can't be nested inside a rule");
        const name = checkKeyframeName(mKf[1]);
        const kf = parseKeyframeBody(name, media, inner);
        if (kf.steps.length) {
          if (!out.keyframes) out.keyframes = [];
          upsertKeyframe(out.keyframes, kf);
        }
        return undefined;
      }
      const mProp = /^@property\b([\s\S]*)$/i.exec(prelude);
      if (mProp) {
        if (parents || media || startingStyle) fail("@property must be at the top level of the stylesheet");
        const prop = parsePropertyBlock(mProp[1].trim(), inner);
        if (!out.properties) out.properties = [];
        upsertProperty(out.properties, prop);
        return undefined;
      }
      if (/^@starting-style\s*$/i.test(prelude)) {
        if (startingStyle) fail("Nested @starting-style isn't supported");
        return parseBlock(inner, parents, media, true, out, depth + 1);
      }
      return fail(`${prelude.split(/[\s(]/)[0]} isn't supported in the root CSS (use @media, @keyframes, @property, or @starting-style)`);
    }
    if (prelude === ":root") {
      if (parents) fail(":root can't be nested inside a rule");
      if (startingStyle) fail(":root can't be inside @starting-style");
      const vars: Root = { vars: {}, rules: [] };
      parseBlock(inner, [":root"], null, false, vars, depth + 1);
      for (const r of vars.rules) {
        if (r.selector !== ":root") fail(":root only holds variables, not nested rules");
        for (const [k, v] of Object.entries(r.styles)) {
          if (!k.startsWith("--")) fail(`:root only holds variables (--name: value); "${kebab(k)}" belongs in a class`);
          if (media) {
            const last = out.rules[out.rules.length - 1];
            if (last && last.selector === ":root" && last.media === media && !last.startingStyle) last.styles[k] = v;
            else out.rules.push({ selector: ":root", media, styles: { [k]: v } });
          } else {
            out.vars[k] = v;
          }
        }
      }
      return undefined;
    }
    return parseBlock(inner, resolveSelectors(prelude, parents), media, startingStyle, out, depth + 1);
  }

  /** Parse root CSS text into { vars, rules, keyframes?, properties? }. Throws (status 400) with a readable message on anything unsupported. */
  function parse(css: unknown): Root {
    const src = String(css ?? "").replace(/\/\*[\s\S]*?\*\//g, " ");
    if (src.includes("/*")) fail("Unclosed /* comment");
    const out: Root = { vars: {}, rules: [] };
    parseBlock(src, null, null, false, out, 0);
    return out;
  }

  /** Class names a selector mentions (including inside :not()/:is()/:has()). */
  const classesIn = (selector: unknown): string[] => [...String(selector).matchAll(/\.([a-zA-Z][\w-]*)/g)].map((m) => m[1]);
  /** Every class the root CSS defines anywhere: these are the classes layers can use. */
  function definedClasses(root: Partial<Root> | null | undefined) {
    const set: Set<string> = new Set();
    for (const r of root?.rules || []) for (const c of classesIn(r.selector)) set.add(c);
    return [...set];
  }
  function definedKeyframes(root: Partial<Root> | null | undefined): string[] {
    const set = new Set<string>();
    for (const kf of root?.keyframes || []) set.add(kf.name);
    return [...set];
  }
  /** A base rule is a plain `.class { … }` outside @media and @starting-style; states, media and nested rules apply on top of layer styles. */
  const isBase = (r: Rule) => !r.media && !r.startingStyle && splitTop(r.selector, ",").every((p) => /^\.[a-zA-Z][\w-]*$/.test(p.trim()));

  // The class a rule can be nested under when writing text: ".card:hover .x" → ".card"; a list nests when every
  // part starts with the same class (".card .a, .card .b" → "& .a, & .b"). Tag selectors stay at the top level.
  function anchorOf(selector: string) {
    let anchor: string | null = null;
    for (const part of splitTop(selector, ",")) {
      const p = part.trim();
      const m = /^\.[a-zA-Z][\w-]*/.exec(p);
      if (!m) return null;
      const rest = p.slice(m[0].length);
      if (rest !== "" && !/^[:\s.]/.test(rest)) return null;
      if (anchor && anchor !== m[0]) return null;
      anchor = m[0];
    }
    return anchor;
  }
  const relativeTo = (selector: string, anchor: string) => splitTop(selector, ",").map((p) => `&${p.trim().slice(anchor.length)}`).join(", ");

  const declLines = (styles: Record<string, string>, pad: string) => Object.entries(styles).map(([k, v]) => `${pad}${kebab(k)}: ${v};`);

  // One rule inside its class block: own declarations directly, others as "&… { }".
  const nestedRule = (r: Rule, anchor: string, pad: string): string[] => (r.selector === anchor ? declLines(r.styles, pad)
    : [`${pad}${relativeTo(r.selector, anchor)} {`, ...declLines(r.styles, `${pad}  `), `${pad}}`]);

  function formatPropertyBlock(p: PropertyRule): string {
    const lines = [`  syntax: ${p.syntax};`, `  inherits: ${p.inherits ? "true" : "false"};`];
    if (p.initialValue) lines.push(`  initial-value: ${p.initialValue};`);
    return `@property ${p.name} {\n${lines.join("\n")}\n}`;
  }

  function formatKeyframeBlock(kf: Keyframe, prefix: string, pad: string): string {
    const stepPad = `${pad}  `;
    const declPad = `${stepPad}  `;
    const steps = kf.steps.filter((st) => Object.keys(st.styles).length > 0)
      .map((st) => `${stepPad}${st.offset} {\n${declLines(st.styles, declPad).join("\n")}\n${stepPad}}`);
    return `${pad}@keyframes ${prefix}${kf.name} {\n${steps.join("\n")}\n${pad}}`;
  }

  function flatPropertiesCss(props: PropertyRule[] | undefined): string {
    if (!props?.length) return "";
    return props.map(formatPropertyBlock).join("\n\n");
  }

  function flatKeyframesCss(keyframes: Keyframe[] | undefined, prefix = "", mediaFn: (q: string) => string = (q) => `@media ${q}`): string {
    if (!keyframes?.length) return "";
    const out: string[] = [];
    for (let i = 0; i < keyframes.length;) {
      const q = keyframes[i].media || "";
      let j = i + 1;
      while (j < keyframes.length && (keyframes[j].media || "") === q) j++;
      const pad = q ? "  " : "";
      const joined = keyframes.slice(i, j).map((kf) => formatKeyframeBlock(kf, prefix, pad)).join("\n\n");
      out.push(q ? `${mediaFn(q)} {\n${joined}\n}` : joined);
      i = j;
    }
    return out.join("\n\n");
  }

  /** Root CSS as readable text: @property, :root variables, @keyframes, then rules nested under their class (&:hover, & .title, @media, @starting-style). Round-trips through parse(). */
  function toText(root: Partial<Root> | null | undefined) {
    const parts: string[] = [];
    if (root?.properties?.length) parts.push(flatPropertiesCss(root.properties));
    const vars = Object.entries(root?.vars || {});
    if (vars.length) parts.push(`:root {\n${vars.map(([k, v]) => `  ${k}: ${v};`).join("\n")}\n}`);
    if (root?.keyframes?.length) parts.push(flatKeyframesCss(root.keyframes));
    const rules = sortWidthMedia(root?.rules || []);
    for (let i = 0; i < rules.length;) {
      const anchor = anchorOf(rules[i].selector);
      let j = i + 1;
      if (anchor) {
        while (j < rules.length && anchorOf(rules[j].selector) === anchor) j++;
        const group = rules.slice(i, j);
        const body: string[] = [];
        for (let k = 0; k < group.length;) {
          const q = group[k].media;
          const ss = Boolean(group[k].startingStyle);
          let l = k + 1;
          if (!q && !ss) { body.push(...nestedRule(group[k], anchor, "  ")); k = l; continue; }
          if (!q && ss) {
            while (l < group.length && !group[l].media && group[l].startingStyle) l++;
            body.push("  @starting-style {", ...group.slice(k, l).flatMap((r) => nestedRule(r, anchor, "    ")), "  }");
            k = l;
            continue;
          }
          while (l < group.length && group[l].media === q) l++;
          body.push(`  @media ${q} {`);
          for (let m = k; m < l;) {
            if (!group[m].startingStyle) {
              body.push(...nestedRule(group[m], anchor, "    "));
              m++;
              continue;
            }
            let n = m + 1;
            while (n < l && group[n].startingStyle) n++;
            body.push("    @starting-style {", ...group.slice(m, n).flatMap((r) => nestedRule(r, anchor, "      ")), "    }");
            m = n;
          }
          body.push("  }");
          k = l;
        }
        parts.push(`${anchor} {\n${body.join("\n")}\n}`);
      } else {
        const media = rules[i].media;
        const ss = Boolean(rules[i].startingStyle);
        while (j < rules.length && !anchorOf(rules[j].selector) && rules[j].media === media && Boolean(rules[j].startingStyle) === ss) j++;
        const pad = `${media ? "  " : ""}${ss ? "  " : ""}`;
        const declPad = `${pad}  `;
        const block = rules.slice(i, j).map((r) => `${pad}${r.selector} {\n${declLines(r.styles, declPad).join("\n")}\n${pad}}`);
        let joined = block.join("\n\n");
        if (ss) {
          const ssPad = media ? "  " : "";
          joined = `${ssPad}@starting-style {\n${joined}\n${ssPad}}`;
        }
        parts.push(media ? `@media ${media} {\n${joined}\n}` : joined);
      }
      i = j;
    }
    return parts.join("\n\n");
  }

  // Parse a (max-width: N) / (min-width: N) clause out of a single @media feature. Returns null when the clause
  // is missing, not width-only, or has anything else in it (an "and" with other features makes the whole rule
  // non-width-only, which the canvas / export treat as a regular @media).
  const WIDTH_MAX_RE = /^\(max-width:\s*([0-9.]+)(px)?\)$/i;
  const WIDTH_MIN_RE = /^\(min-width:\s*([0-9.]+)(px)?\)$/i;
  // The `(max-width: 640px)` and `(min-width: 641px)` form, which the parser has already normalised to
  // "max-width: 640px" / "min-width: 641px".
  const maxWidthOf = (q: string): number | null => {
    const feats = (q.match(/\([^()]*\)/g) || []);
    if (feats.length !== 1) return null;
    const m = WIDTH_MAX_RE.exec(feats[0].trim());
    return m ? parseFloat(m[1]) : null;
  };
  const minWidthOf = (q: string): number | null => {
    const feats = (q.match(/\([^()]*\)/g) || []);
    if (feats.length !== 1) return null;
    const m = WIDTH_MIN_RE.exec(feats[0].trim());
    return m ? parseFloat(m[1]) : null;
  };

  /**
   * Reorder `rules` so base (no-@media, non-@starting-style) rules hoist to the top of their anchor group, and
   * everything else keeps source order.
   */
  function sortWidthMedia(rules: Rule[]): Rule[] {
    type Group = { anchor: string | null, rules: Rule[] };
    const groups: Group[] = [];
    for (const r of rules) {
      const a = anchorOf(r.selector);
      const last = groups[groups.length - 1];
      if (last && last.anchor === a) last.rules.push(r);
      else groups.push({ anchor: a, rules: [r] });
    }
    const rank = (r: Rule): number => (r.media || r.startingStyle ? 0 : -1);
    for (const g of groups) g.rules.sort((a, b) => rank(a) - rank(b));
    const out: Rule[] = [];
    for (const g of groups) out.push(...g.rules);
    return out;
  }

  /** Plain (un-nested) CSS for a list of rules, grouping consecutive rules that share (@media, @starting-style). */
  function flatCss(rules: Rule[], { selector = (s) => s, media = (q) => `@media ${q}` }: { selector?: (s: string) => string, media?: (q: string) => string } = {}) {
    const out: string[] = [];
    const sorted = sortWidthMedia(rules);
    for (let i = 0; i < sorted.length;) {
      let j = i + 1;
      const q = sorted[i].media;
      const ss = Boolean(sorted[i].startingStyle);
      while (j < sorted.length && sorted[j].media === q && Boolean(sorted[j].startingStyle) === ss) j++;
      const pad = `${q ? "  " : ""}${ss ? "  " : ""}`;
      const declPad = `${pad}  `;
      const block = sorted.slice(i, j).map((r) => `${pad}${selector(r.selector)} {\n${declLines(r.styles, declPad).join("\n")}\n${pad}}`);
      let joined = block.join("\n\n");
      if (ss) {
        const ssPad = q ? "  " : "";
        joined = `${ssPad}@starting-style {\n${joined}\n${ssPad}}`;
      }
      out.push(q ? `${media(q)} {\n${joined}\n}` : joined);
      i = j;
    }
    return out.join("\n\n");
  }

  // ---------------------------------------------------------------- canvas (editor) rendering
  // On the canvas, layer classes are prefixed (wc-card) so they can't collide with the editor's own CSS, every
  // selector is scoped to the canvas world, and width-only @media queries become @container queries against the
  // artboard, so a 390px artboard gets its mobile styles even though the editor window is wide.
  const CANVAS_PREFIX = "wc-";
  const scopeSelector = (sel: string, scope: string) => splitTop(sel, ",").map((p) => {
    const part = p.trim().replace(/\.([a-zA-Z][\w-]*)/g, `.${CANVAS_PREFIX}$1`);
    return part === ":root" ? scope : `${scope} ${part}`;
  }).join(", ");
  function widthOnly(q: string) {
    const t = q.replace(/^\s*(only\s+)?(screen|all)\s+and\s+/i, "");
    const feats = t.match(/\([^()]*\)/g) || [];
    if (!feats.length) return null;
    if (t.replace(/\([^()]*\)/g, "").replace(/\b(and|or)\b/gi, "").trim()) return null;
    return feats.every((f) => /\b(min-|max-)?width\b/i.test(f)) ? t : null;
  }

  function scopeRuleListAnimations(rules: Rule[], defined: Set<string>): Rule[] {
    if (!defined.size || !rules.length) return rules;
    return rules.map((r) => {
      let next: Record<string, string> | null = null;
      for (const [k, v] of Object.entries(r.styles)) {
        const sv = scopeAnimationValue(k, v, defined, CANVAS_KEYFRAME_PREFIX);
        if (sv !== v) {
          if (!next) next = { ...r.styles };
          next[k] = sv;
        }
      }
      return next ? { ...r, styles: next } : r;
    });
  }

  /**
   * Stylesheet for a canvas: @property, variables, top-level @keyframes (wk- prefixed), base classes,
   * each layer's own styles, then states / media / @starting-style / nested rules on top.
   */
  function canvasCssParts(root: Partial<Root> | null | undefined, scope: string) {
    const rules = root?.rules || [];
    const vars = Object.entries(root?.vars || {});
    const keyframes = root?.keyframes || [];
    const props = root?.properties || [];
    const definedKfs = new Set(keyframes.map((kf) => kf.name));
    const headKeyframes = keyframes.filter((kf) => !kf.media);
    const tailKeyframes = keyframes.filter((kf) => Boolean(kf.media));
    const baseRules = scopeRuleListAnimations(rules.filter(isBase), definedKfs);
    const contextual = scopeRuleListAnimations(rules.filter((r) => !isBase(r)), definedKfs);
    const sel = (s: string) => scopeSelector(s, scope);
    const isRootOnly = (s: string) => splitTop(s, ",").every((p) => p.trim() === ":root");
    const containerContextual = contextual.filter((r) => !isRootOnly(r.selector) && r.media && widthOnly(r.media));
    const mediaContextual = contextual.filter((r) => isRootOnly(r.selector) || !r.media || !widthOnly(r.media));
    const containerRules = containerContextual.length > 0;
    const containerTail = flatCss(containerContextual, { selector: sel, media: (q: string) => `@container weft-artboard ${widthOnly(q)}` });
    const mediaTail = flatCss(mediaContextual, { selector: sel, media: (q: string) => `@media ${q}` });
    const kfTail = flatKeyframesCss(tailKeyframes, CANVAS_KEYFRAME_PREFIX);
    return {
      head: [
        flatPropertiesCss(props),
        vars.length ? `${scope} {\n${vars.map(([k, v]) => `  ${k}: ${v};`).join("\n")}\n}` : "",
        containerRules ? `${scope} > [data-node-id]:not([data-intrinsic-width]) { container: weft-artboard / inline-size; }` : "",
        flatKeyframesCss(headKeyframes, CANVAS_KEYFRAME_PREFIX),
        flatCss(baseRules, { selector: sel }),
      ].filter(Boolean).join("\n\n"),
      tail: [kfTail, containerTail, mediaTail].filter(Boolean).join("\n\n"),
    };
  }

  // Layers' own styles as rules. `selectorOf(id)` picks how a layer is targeted (default: its data-node-id).
  function layerCss(
    layers: [string, Record<string, string> | null | undefined][],
    scope: string,
    selectorOf: (id: string) => string = (id) => `[data-node-id="${id}"]`,
    keyframeNames?: string[],
  ) {
    const defined = keyframeNames?.length ? new Set(keyframeNames) : null;
    return flatCss(layers.filter(([, st]) => st && Object.keys(st).length)
      .map(([id, st]) => {
        const raw = st as Record<string, string>;
        if (!defined) return { selector: `${scope} ${selectorOf(id)}`, styles: raw };
        let next: Record<string, string> | null = null;
        for (const [k, v] of Object.entries(raw)) {
          const sv = scopeAnimationValue(k, v, defined, CANVAS_KEYFRAME_PREFIX);
          if (sv !== v) {
            if (!next) next = { ...raw };
            next[k] = sv;
          }
        }
        return { selector: `${scope} ${selectorOf(id)}`, styles: next || raw };
      }));
  }

  function canvasCss(root: Partial<Root> | null | undefined, layers: [string, Record<string, string> | null | undefined][], scope: string) {
    const { head, tail } = canvasCssParts(root, scope);
    return [head, layerCss(layers, scope, undefined, definedKeyframes(root)), tail].filter(Boolean).join("\n\n");
  }

  return {
    VAR_NAME_RE, CLASS_NAME_RE, KEYFRAME_NAME_RE, CANVAS_PREFIX, CANVAS_KEYFRAME_PREFIX,
    parse, toText, flatCss, flatKeyframesCss, flatPropertiesCss, checkSelector, checkMedia,
    checkKeyframeName, checkKeyframeOffset, animationNamesIn, scopeAnimationValue,
    classesIn, definedClasses, definedKeyframes,
    isBase, canvasCss, canvasCssParts, layerCss, kebab, camel, splitTop,
    sortWidthMedia, maxWidthOf, minWidthOf,
  };
})();
