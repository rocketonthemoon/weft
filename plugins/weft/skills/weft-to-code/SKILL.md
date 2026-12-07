---
name: weft-to-code
description: Implement a weft design in the user's codebase, matching it exactly. Use when the user asks to build, code, implement or convert a weft screen, artboard, component or selection into React, HTML/CSS or their app's own framework and styles.
---

# From weft design to code

weft layers are already HTML and CSS, so the design is the spec: read it, then write it in the codebase's own
components, styles and tokens.

## Read the design

1. `get_selection()`, or find the artboard with `get_basic_info()` / `find_nodes({ name })`.
2. `get_screenshot({ nodeIds: [id] })` to see the target.
3. `get_jsx({ nodeId: id, format: "jsx" })` for the structure as React (components become `<Name />` with a prop per
   text slot; shared classes become `className`), or `format: "html"` for plain HTML.
4. `get_root_css({ format: "css" })` for the variables and classes the design uses, or
   `design_tokens({ action: "export" })` for the same variables as W3C tokens.
5. `get_computed_styles({ nodeIds })` when you need exact measured sizes or positions.
6. Images and icons: `list_assets()` for uploaded image URLs; `search_design_system({ kinds: ["icons"] })` for icons.

## Write it

- Map weft variables onto the codebase's existing tokens (theme, CSS variables, Tailwind config) before adding new
  ones; add only what is missing.
- Reuse the codebase's components wherever the design uses the same pattern; weft components map to new or
  existing components one to one.
- Keep the layout model: weft uses flexbox and gap; artboards start at 0,0 in code.
- Responsive: each artboard width (390, 768, 1280…) is a breakpoint; the classes' `@media` rules show the changes.

## Check

Run the app, screenshot it at the artboard's width and compare it with `get_screenshot` of the design. Fix spacing,
type and colour differences before you finish.
