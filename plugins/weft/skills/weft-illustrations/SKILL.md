---
name: weft-illustrations
description: Create website-ready monochrome ink or multi-color vector SVG illustrations in Weft's Illustrations Playground and insert them directly into web pages via MCP. Use whenever a user asks to illustrate, draw, trace, vectorize, or refine a reusable SVG illustration, mascot, spot graphic, or hero artwork.
---

# Weft Vector Illustrations Studio (`=svg`)

Use Weft's Illustration Store and `art-struct/1.0` compiler to produce clean, scalable **monochrome ink** (`editorial-ink`) or **multi-color editorial vector** (`editorial-color` / `spot-vector` / `hero-vector`) SVG illustrations that insert directly as editable `<svg>` DOM onto any Weft web design.

Always call `list_illustrations` first to avoid duplicating existing assets in the Store.

---

## Vector Creation Workflows

1. **Direct clean `<svg>` (`svgMarkup`) — Best for custom hand-crafted vectors (with or without color):**
   - When you want complete control over smooth cubic curves, rounded caps, gradients, or multi-color editorial characters (e.g. curly hair, glasses, apparel, spot icons), build a clean self-contained `<svg>` string and pass `svgMarkup` directly to `art_struct_create`:
     ```json
     art_struct_create({
       "name": "Curly Reader (Color)",
       "svgMarkup": "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 400 400\" width=\"400\" height=\"400\">...</svg>"
     })
     ```
   - Automatically detects monochrome vs multi-color palettes, wraps a companion `art-struct/1.0` spec, saves as `kind: "vector"`, and streams live to any Playground user in **Follow** mode.

2. **Pixel-accurate vectorization (`traceImagePath` / `traceImageData`):**
   - Monochrome ink linework (**without color**, clean B&W `evenodd` cutouts):
     ```json
     art_struct_create({
       "name": "Curly Reader Ink",
       "traceImagePath": "C:/path/to/sketch.png",
       "traceMode": "mono",
       "traceThreshold": 140,
       "transparent": true
     })
     ```
   - Multi-color editorial vectors (**with color**, flat palette layers + crisp ink contours):
     ```json
     art_struct_create({
       "name": "Curly Reader Color",
       "traceImagePath": "C:/path/to/artwork.png",
       "traceMode": "color",
       "traceColors": 6,
       "transparent": true
     })
     ```

3. **Structured `art-struct/1.0` vector presets + surgical ID patching (`art_struct_patch`):**
   - Start from `"editorial-color"`, `"editorial-ink"`, `"spot-vector"`, or `"hero-vector"`:
     ```json
     art_struct_create({
       "preset": "editorial-color",
       "name": "Hero Vector",
       "width": 1440,
       "height": 800,
       "transparent": true
     })
     ```
   - Refine individual elements without regenerating the whole artwork using `art_struct_patch` (ID predicates like `/layout/actors[@id='focal-subject']/fill`), then verify via `art_struct_get`.

4. **Place onto a website artboard (`art_struct_compile` / `insert_illustration`):**
   - Drop the crisp vector SVG onto any artboard:
     ```json
     insert_illustration({
       "illustrationId": "il-...",
       "parentId": "<artboardId>",
       "maxWidth": 520
     })
     ```
   - Verify rendered quality on the website with `get_screenshot` and `audit_artboard`, then call `finish_working_on_nodes`.

---

## Vector `art-struct/1.0` Rules

- Styles: `"editorial-ink"` (monochrome ink), `"editorial-color"` (multi-color flat vector + ink strokes), `"flat-vector"`, `"duotone-vector"`, or `"painterly-vector"`.
- Coordinates in `art-struct/1.0` (`bounds`, `points`, `pathD`) are normalized `0.0..1.0` relative to `frame.width x frame.height`.
- Use `fillRule: "evenodd"` for multi-loop ink paths with inner cutouts, and explicit `stroke`, `strokeWidth`, and `strokeLinecap: "round"` for crisp editorial linework.
- Keep `intent.climaxNode` `contrastBudget` at least `0.05` higher than non-focal nodes when `enforceContrastHierarchy` is enabled.
