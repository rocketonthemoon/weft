---
name: weft-design-system
description: Set up, audit or extend a weft project's design system (root CSS variables, shared classes, components, icons and W3C design tokens). Use when the user asks for tokens, a style guide, a theme, dark mode, a component library, consistent styles, or to import styles or tokens from another project or a tokens.json file.
---

# Growing a weft design system

A weft project's design system is its **root CSS** (variables in `:root` and shared classes, with states, nesting and
`@media`), its **components** (reusable layer trees whose instances follow edits) and its **icons**. Every change
restyles every layer that uses it, on every screen.

## Look first

- `search_design_system({ query: "" })` lists everything; narrow with a query ("color", "space", "button") or
  `kinds: ["variables" | "classes" | "components" | "icons"]`.
- `get_root_css({ format: "summary" })` adds per-class usage and the unused classes and variables.

## Tokens

- Name variables by role, not value: `--color-primary`, `--color-text-muted`, `--space-4`, `--radius-md`,
  `--font-size-body`, `--shadow-1`.
- Add or change them in one call: `update_root_css({ css: ":root { --color-primary: #0f62fe; --space-4: 16px; }" })`.
  `null` removes one through the structured form: `update_root_css({ vars: { "--old": null } })`.
- Dark mode: `@media (prefers-color-scheme: dark) { :root { --color-bg: #0a0b0d; } }`.
- W3C design tokens: `design_tokens({ action: "export" })` returns tokens.json;
  `design_tokens({ action: "import", tokens, mode: "merge" | "replace" })` reads one in.
- From another project: `import_root_css({ sourceProjectId, varsOnly, classes })`.

## Classes

- One class per repeated pattern (`.card`, `.btn`, `.btn--primary`), built from variables only.
- States and breakpoints live in the class, nested: `.btn { &:hover { … } @media (max-width: 640px) { … } }`.
- When two layers repeat the same inline styles, move them into a class and swap the layers over with
  `update_nodes_matching({ … addClasses, styles })`.

## Components and icons

- `create_component({ name, nodeId })` turns a finished layer into a component (it becomes the first instance), or
  `create_component({ name, html })` with `data-slot="title"` for the parts instances may override.
- `instantiate_component({ component, parentId, overrides })` places one; `update_component` changes every instance.
- `register_icons({ icons: [{ name, svg }] })` once, then `<icon name="…" />` anywhere in `write_html`.

## Check

`write_html` and `update_styles` return lint hints when a layer uses a raw colour, spacing, radius or font size that
should be a variable; `audit_artboard({ nodeIds, checkContrast: true })` checks contrast. Fix them by pointing the
layers at variables or classes, not by hand-editing each layer.
