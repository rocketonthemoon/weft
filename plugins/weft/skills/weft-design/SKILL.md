---
name: weft-design
description: Design screens, pages or components on the weft canvas through its MCP tools. Use when the user asks to design, mock up, lay out or redesign a screen, landing page, app view, dashboard or component in weft, or to change something already on the canvas.
---

# Designing on the weft canvas

weft is a live HTML/CSS canvas. Every layer is a real DOM node, styled by the project's shared root CSS (variables
and classes) plus inline overrides. You work through the `weft` MCP server; the user watches the canvas update live.

## Before you write

1. `get_guide()` once per session (or `get_guide({ topic })` for one section).
2. `get_basic_info()`: the open project, its pages, the artboards on the current page, fonts, open comments.
3. `get_selection()` when the request says "this", "here" or "the selected…".
4. `search_design_system({ query })` for each kind of thing you will need (for example "primary", "radius", "button",
   "card", "arrow"). Reuse what exists: `var(--name)` for variables, `class="name"` for classes, components through
   `instantiate_component`, icons as `<icon name="…" />`. Only invent what is missing.

## Build

1. New screen: `create_artboard({ name, width, height: "fit-content", styles: { backgroundColor: "var(--color-bg)" } })`. Mobile is 390 wide, desktop 1280+.
2. Add the variables and classes the screen needs in one `update_root_css({ css })` call (real CSS with nesting,
   states and `@media`).
3. Write the screen one section at a time (nav, hero, features, footer; about 10–40 layers each):
   `start_section({ parentId, name, height })` and then `write_html({ parentId, html })`, back to back.
   - Use flexbox and gap for layout, not absolute positioning.
   - Name layers with `data-name="…"`. Colours, type and spacing come from `var(--…)`.
   - Repeated parts: write one, check it, then repeat it or make it a component (`create_component`).
4. After the first section, take one `get_screenshot({ nodeIds: [artboardId] })` to check the look. Don't screenshot
   every section.

## Edit

- Batch every change into one call: `update_styles({ updates: [...] })`, or `update_node({ updates: [{ nodeId, text, name, … }] })`
  for text, names, classes and attributes. Then `move_nodes`, `duplicate_nodes`, `delete_nodes`.
- Rebuild a layer in place: `write_html({ targetNodeId, mode: "replace", html })`.
- Absolutely positioned layers: `align_nodes({ nodeIds, action })` (left, center, right, top, middle, bottom,
  distribute-h, distribute-v, tidy) instead of working out left/top yourself.
- Vector shapes: `boolean_nodes({ nodeIds, op })` with union, subtract (first minus the rest), intersect or
  difference; `op: "flatten"` makes one plain path; `op: "split"` breaks a path apart.
- Draw new vectors with `write_html` (`<svg viewBox="…"><path d="…" /></svg>`). Reshape existing ones point by point:
  `edit_path({ nodeId })` lists the points, then `edit_path({ nodeId, edits: [{ op: "move", index, x, y }, { op: "mode",
  index, mode: "mirrored" }, { op: "insert", x, y }, …] })` moves, smooths, adds or deletes points in one step. For multi-part canvas vectors and Booleans see `weft-vector`; for reusable or traced Illustration Store SVGs (`art_struct_create`, `insert_illustration`), see `weft-illustrations`.
- Detach a component instance: `update_node({ nodeId, detachComponent: true })`.
- `undo()` takes back only your own last step. Use `save_checkpoint({ name })` before a big rewrite.

## Finish

1. `get_screenshot` and `audit_artboard({ nodeIds })` on the finished screen. Fix what they find in one batched call.
2. `set_selection({ nodeIds })` to show the user the result, then `finish_working_on_nodes()`.
3. Questions or choices for the user: `create_comment({ nodeId, text })` pins them on the layer they're about.
