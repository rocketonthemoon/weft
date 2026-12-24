/**
 * Runs in the app's page: what is known of some elements and of everything around them. Each place is the way
 * from <html> to an element, by number. It has to work alone, because its text is sent there. The core finds the
 * code with it (internal/source).
 */
export function trace(places, had = []) {
  const at = (place) => { let e = document.documentElement; for (const i of place) e = e?.children[i]; return e; };
  const texts = new Map(had.map((h) => [at(h.place), h.text]));
  const nodes = [];
  const known = new Map();
  const list = (first, next, max = 40) => {
    const out = [];
    for (let x = first; x && out.length < max; x = next(x)) out.push(x);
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
    const node = { up, tag: e.localName, classes: [...e.classList], attrs, text: (texts.get(e) ?? text).slice(0, 2000), kids: [...e.children].slice(0, 60).map((k) => k.localName), nth, at: "", files: [], owners: [] };
    // What frameworks tell in development. They may keep it elsewhere tomorrow; then the core does without.
    try {
      const at = e.__svelte_meta?.loc;
      if (at?.file) node.at = `${at.file}:${at.line}:${at.column + 1}`;
      node.files = list(e.__vueParentComponent, (c) => c.parent).map((c) => c.type?.__file).filter((f) => typeof f === "string");
      const key = Object.keys(e).find((k) => k.startsWith("__reactFiber$"));
      const name = (o) => { const t = o.type?.render ?? o.type?.type ?? o.type; return o.name ?? t?.displayName ?? t?.name; };
      node.owners = list(key && e[key]._debugOwner, (o) => o._debugOwner ?? o.owner).map(name).filter((n) => typeof n === "string" && n);
    } catch {
      // as if there was no framework
    }
    nodes.push(node);
    known.set(e, nodes.length - 1);
    return nodes.length - 1;
  };
  const ask = places.map((place) => add(at(place)));
  return { nodes, ask };
}
