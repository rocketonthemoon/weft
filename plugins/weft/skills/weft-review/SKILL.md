---
name: weft-review
description: Review and polish a weft design, and act on reviewer comments left on the canvas. Use when the user asks to address, resolve or reply to comments or feedback in weft, to QA, audit, check or polish a screen, or to fix layout, overflow, contrast or consistency problems.
---

# Reviewing a weft design

## Comments

1. `comments({ action: "list", status: ["open", "replied"] })` lists the threads, each pinned to a layer.
2. For each one: `inspect_nodes({ nodeIds: [nodeId] })` (and `get_screenshot` when it's visual), make the change in
   place (`update_styles`, `update_node`, or `write_html` with `mode: "replace"`, which keeps the thread), then
   `comments({ action: "reply", id, text })` saying what you changed. The reply links your edit so the reviewer can check or
   undo it. Only the user resolves a thread.
3. Something you need the user to decide: `comments({ action: "create", nodeId, text })` on the layer it's about.

## Audit

1. `audit_artboard({ nodeIds: [artboardId] })`: broken images, overflow and clipping, missing fonts and glyphs,
   small tap targets, contrast (`checkContrast: true`), overlapping siblings and stacking. The lint hints that
   `write_html` and `update_styles` return point out raw values that should be variables.
2. `get_screenshot({ nodeIds: [artboardId] })` to see it; pass `widths` to check breakpoints.
3. Fix everything in as few calls as possible: one `update_styles` with every change, one `update_node({ updates })`
   for text and names. Prefer fixing the shared class or variable over each layer.
4. Messy absolute layouts: `manage_nodes` with `action: "align"` and `align: "tidy" | "distribute-h" | "distribute-v"`.
5. Screenshot once more, then `agent_session({ action: "finish" })`.

## What to check by eye

- Spacing on the scale (`var(--space-*)`), aligned edges, consistent gaps in repeated rows.
- Type: a few sizes from variables, line lengths that wrap (give text a width or a flex parent).
- Every colour from a variable; text contrast at least 4.5:1.
- Content that clips: set the artboard height to `fit-content`.
