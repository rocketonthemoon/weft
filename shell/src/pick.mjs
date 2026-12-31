/**
 * Runs in the app's page: what is known of some elements and of everything around them. Each place is the way
 * from <html> to an element, by number. It has to work alone, because its text is sent there. The core finds the
 * code with it (internal/source).
 */
export function trace(places, had = [], astro = [], hints = null) {
  const at = (place) => { let e = document.documentElement; for (const i of place) e = e?.children[i]; return e; };
  const texts = new Map(had.map((h) => [at(h.place), h.text]));
  const astroByEl = new Map();
  if (Array.isArray(astro)) {
    for (let i = 0; i < places.length && i < astro.length; i++) {
      if (astro[i] && typeof astro[i] === "object") astroByEl.set(at(places[i]), astro[i]);
    }
  }
  const nodes = [];
  const known = new Map();
  const list = (first, next, max = 40) => {
    const out = [];
    for (let x = first; x && out.length < max; x = next(x)) out.push(x);
    return out;
  };
  // React keeps where each tag was written: older versions the place, newer ones a stack of the script.
  const scripts = new Map();
  const told = (of, sure) => {
    const at = of?._source ?? of?._debugSource;
    if (typeof at?.fileName === "string") return { file: at.fileName, line: at.lineNumber, col: at.columnNumber ?? 0, sure };
    const [, url, line, col] = String(of?._debugStack?.stack ?? "").split("\n")[2]?.match(/((?:https?|blob):\S+?):(\d+):(\d+)\)?$/) ?? [];
    if (!url) return null;
    if (!scripts.has(url)) {
      const got = performance.getEntriesByName(url).find((r) => r.initiatorType !== "fetch");
      if (url.startsWith("blob:") || got?.decodedBodySize) scripts.set(url, { url, size: got?.decodedBodySize || null });
    }
    return { url, line: +line, col: +col, sure };
  };
  const made = (fiber, e) => {
    const props = e[Object.keys(e).find((k) => k.startsWith("__reactProps$"))];
    const out = [];
    let f = fiber.alternate?.memoizedProps === props ? fiber.alternate : fiber;
    while (f && out.length < 8) {
      // A fiber may keep the place that it was first made at. What its parent holds now was made by the code of now.
      let now = null;
      const seek = (x, deep) => {
        if (now || !x || typeof x !== "object" || deep > 6) return;
        if (Array.isArray(x)) x.forEach((y) => seek(y, deep + 1));
        else if (x.props) {
          if (x.props === f.memoizedProps) now = x;
          else if (typeof x.type === "symbol") seek(x.props.children, deep + 1);
        }
      };
      for (let up = f.return, n = 0; up && !now && n < 12; up = up.return, n++) {
        seek(Array.isArray(up.memoizedProps) ? up.memoizedProps : up.memoizedProps?.children ?? up.memoizedProps, 0);
      }
      const at = told(now, true) ?? told(f, false);
      if (at) out.push(at);
      // The element may be the outermost one of a component, such as a link of a library: then that was written in the project.
      do f = f.return; while (f && typeof f.type !== "string" && !f.stateNode?.containerInfo && typeof f.type !== "function" && !f.type?.render && !f.type?.type);
      if (typeof f?.type === "string" || f?.stateNode?.containerInfo) break;
    }
    return out;
  };
  const add = (e) => {
    if (!e || e.nodeType !== 1) return -1;
    if (known.has(e)) return known.get(e);
    const up = add(e.parentElement);
    const attrs = {};
    for (const a of e.attributes) if (a.name !== "class" && a.name !== "style") attrs[a.name] = a.value.slice(0, 500);
    let nth = 0;
    for (let p = e.previousElementSibling; p; p = p.previousElementSibling) if (p.tagName === e.tagName) nth++;
    let text = "";
    for (const n of e.childNodes) if (n.nodeType === 3 && text.length < 2000) text += n.data;
    const node = { up, tag: e.localName, classes: [...e.classList], attrs, text: (texts.get(e) ?? text).slice(0, 2000), kids: [...e.children].slice(0, 60).map((k) => k.localName), nth, at: "", files: [], owners: [], made: [] };
    // What frameworks tell in development. They may keep it elsewhere tomorrow; then the core does without.
    try {
      const files = [];
      const addFile = (f) => { if (typeof f === "string" && f && files.length < 20 && !files.includes(f)) files.push(f); };
      if (hints?.readSvelteHint) {
        const svelte = hints.readSvelteHint(e);
        if (svelte) {
          if (svelte.at) node.at = svelte.at;
          else if (svelte.mismatch) node.svelteMismatch = svelte.reason || "mismatch";
          for (const f of svelte.files ?? []) addFile(f);
        }
      } else {
        const at = e.__svelte_meta?.loc;
        if (at?.file) node.at = `${at.file}:${at.line}:${at.column + 1}`;
      }
      for (const f of list(e.__vueParentComponent, (c) => c.parent).map((c) => c.type?.__file)) addFile(f);
      const key = Object.keys(e).find((k) => k.startsWith("__reactFiber$"));
      const name = (o) => { const t = o.type?.render ?? o.type?.type ?? o.type; return o.name ?? t?.displayName ?? t?.name; };
      node.made = key ? made(e[key], e) : [];
      node.owners = list(key && e[key]._debugOwner, (o) => o._debugOwner ?? o.owner).map(name).filter((n) => typeof n === "string" && n);
      if (!node.made.length && hints?.readPreactHint) {
        const preact = hints.readPreactHint(e);
        if (preact) {
          if (preact.made?.length) node.made = preact.made;
          for (const f of preact.files ?? []) addFile(f);
          for (const o of preact.owners ?? []) if (!node.owners.includes(o) && node.owners.length < 20) node.owners.push(o);
        }
      }
      if (hints?.readAstroHint) {
        const astroHint = hints.readAstroHint(e, null, astroByEl.get(e) ?? null);
        if (astroHint) {
          if (!node.at && astroHint.at) node.at = astroHint.at;
          for (const f of astroHint.files ?? []) addFile(f);
        }
      }
      node.files = files;
    } catch {
      // as if there was no framework
    }
    nodes.push(node);
    known.set(e, nodes.length - 1);
    return nodes.length - 1;
  };
  const ask = places.map((place) => add(at(place)));
  return { nodes, ask, scripts: [...scripts.values()] };
}
