---
name: weft-design
description: Design screens, pages or components on the weft canvas through its MCP tools. Use when the user asks to design, mock up, lay out or redesign a screen, landing page, app view, dashboard or component in weft, or to change something already on the canvas.
---

# Designing on the weft canvas

weft is a live HTML/CSS canvas. Every layer is a real DOM node, styled by the project's shared root CSS (variables
and classes) plus inline overrides. You work through the `weft` MCP server; the user watches the canvas update live.

## Before you write

1. `get_basic_info()`: the open project, its pages, the artboards on the current page, fonts, open comments. Call `get_guide({ topic })` only if you need detailed syntax or reference rules.
2. `inspect_nodes()` (with no arguments) when the request says "this", "here" or "the selected…".
3. `search_design_system({ query })` for each kind of thing you will need (for example "primary", "radius", "button",
   "card", "arrow"). Reuse what exists: `var(--name)` for variables, `class="name"` for classes, components through
   `components({ action: "instantiate", … })`, icons as `<icon name="…" />`. Only invent what is missing.

## Build

1. New screen: `create_artboard({ name, pageName, width, height: "fit-content", styles: { backgroundColor: "var(--color-bg)" } })` (`pageName` finds or creates the page; pass optional `html` to scaffold & populate in one call). Mobile is 390 wide, desktop 1280+.
2. Add the variables, classes, and animations the screen needs in one `root_css({ action: "update", css })` call (real CSS with nesting,
   states, `@keyframes`, `@starting-style`, `@property`, and `@media`, including `@media (prefers-reduced-motion: reduce)`).
3. Write larger screens section by section (`write_html({ parentId, html })`, about 10–40 layers per section; optionally announce with `agent_session({ action: "start_section", parentId, name, height })`):
   - Use flexbox and gap for layout, not absolute positioning.
   - Name layers with `data-name="…"`. Colours, type and spacing come from `var(--…)`.
   - Repeated parts: write one, check it, then repeat it or make it a component (`components({ action: "create", … })`).
4. After the first section (or screen), take one `get_screenshot({ nodeIds: [artboardId] })` to check the look. Don't screenshot
   every section.

## Edit

- Batch every change into one call: `update_styles({ updates: [...] })`, or `update_node({ updates: [{ nodeId, text, name, … }] })`
  for text, names, classes and attributes. Use `manage_nodes` with `action: "move"`, `"duplicate"`, `"delete"`, or `"update_matching"`.
- Rebuild a layer in place: `write_html({ targetNodeId, mode: "replace", html })`.
- Absolutely positioned layers: `manage_nodes({ action: "align", nodeIds, align })` (left, center, right, top, middle, bottom,
  distribute-h, distribute-v, tidy) instead of working out left/top yourself.
- Vector shapes: `boolean_nodes({ nodeIds, op })` with union, subtract (first minus the rest), intersect or
  difference; `op: "flatten"` makes one plain path; `op: "split"` breaks a path apart.
- Draw new vectors with `write_html` (`<svg viewBox="…"><path d="…" /></svg>`). Reshape existing ones point by point:
  `edit_path({ nodeId })` lists the points, then `edit_path({ nodeId, edits: [{ op: "move", index, x, y }, { op: "mode",
  index, mode: "mirrored" }, { op: "insert", x, y }, …] })` moves, smooths, adds or deletes points in one step. For multi-part canvas vectors and Booleans see `weft-vector`; for reusable or traced Illustration Store SVGs (`illustration_create`, `illustrations`), see `weft-illustrations`.
- Detach a component instance: `update_node({ nodeId, detachComponent: true })`.
- `history({ action: "undo" })` takes back only your own last step. Use `checkpoints({ action: "save", name })` before a big rewrite.

## Finish

1. `get_screenshot` and `audit_artboard({ nodeIds })` on the finished screen. Fix what they find in one batched call.
2. `agent_session({ action: "select", nodeIds })` to show the user the result, then `agent_session({ action: "finish" })`.
3. Questions or choices for the user: `comments({ action: "create", nodeId, text })` pins them on the layer they're about.
