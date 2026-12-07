---
name: weft-illustrations
description: Design reproducible paintings, chiaroscuro portraits, hero scenes, and spot illustrations in weft's Illustrations Playground and Illustration Store using the art-struct/1.0 MCP workflow (art_struct_create, art_struct_validate, art_struct_get, art_struct_patch, art_struct_compile, insert_illustration, list_illustrations). Use when the user asks for painterly artwork, illustrated hero scenes, portraits, or reusable Illustration Store assets rather than plain icons.
---

# Illustrations & Paintings with `art-struct/1.0` in weft

weft's Illustrations Playground pairs a structured compositional compiler (`art-struct/1.0`) with deterministic seeded brushwork (`sfumato`, `oil`, `charcoal`, `liner`, `watercolor`) and the cross-project Illustration Store. Author scenes declaratively via `art_struct_*` tools rather than writing huge fragile SVG strings by hand.

> Use `weft-vector` when you only need geometric brand marks, UI icons (`register_icons`), or live Boolean silhouettes. Use `weft-illustrations` for chiaroscuro portraits, multi-plane narrative scenes, atmospheric hero artwork, and reusable Illustration Store assets.

---

## Core Workflow

1. **Inspect existing artwork**: Call `list_illustrations({ query })` to reuse assets already in the Illustration Store before creating duplicates.
2. **Draft or instantiate from an archetype (`art_struct_create`)**:
   - Start fast from `"mona-lisa"` (3:4 portrait, linen grain, `sfumato-oil`), `"narrative"` (16:9 multi-plane hero landscape + figure), or `"spot"` (1:1 emblem):
     ```json
     art_struct_create({
       "preset": "mona-lisa",
       "name": "Velvet Portrait",
       "width": 1200,
       "height": 1600
     })
     ```
   - Or supply a full custom `spec` JSON validated strictly (`strict: true`, default).
   - Dry-run candidate specs safely at any time with `art_struct_validate({ spec })` before saving.
3. **Inspect structure and values (`art_struct_get`)**:
   - `mode: "structure"` — check bounding frames, `z` stacking order, `climaxNode` negative-space clearance, `gaze`/`gesture` arrows, and key-light azimuth vector.
   - `mode: "value"` — check pure grayscale chiaroscuro separation and tonal hierarchy.
   - `mode: "artwork"` — inspect the compiled painterly `<svg>` (with `<defs>` lighting gradients and `<feGaussianBlur>` sfumato edges).
4. **Iterate cleanly with ID-addressed patches (`art_struct_patch`)**:
   - Patch by stable node/light ID instead of fragile numeric array indices, and pass `baseRev` so concurrent edits in Playground Studio are never overwritten:
     ```json
     art_struct_patch({
       "illustrationId": "il-...",
       "baseRev": 1,
       "ops": [
         { "op": "replace", "path": "/light/sources[@id='key-northern']/azimuthDeg", "value": 160 },
         { "op": "replace", "path": "/layout/actors[@id='sitter']/contrastBudget", "value": 0.98 }
       ]
     })
     ```
   - On invariant violations, strict patches roll back atomically and return exact `path`, `message`, and remediation `hint`.
5. **Compile and place into a website (`art_struct_compile` / `insert_illustration`)**:
   - Place the illustration directly onto a website artboard:
     ```json
     art_struct_compile({
       "illustrationId": "il-...",
       "insert": true,
       "parentId": "<artboardId>",
       "maxWidth": 520
     })
     ```
   - For non-`art-struct` Store paintings, call `insert_illustration({ illustrationId, parentId, maxWidth })`.
   - Verify placement on the live web design with `get_screenshot({ nodeIds })` and `audit_artboard({ nodeIds })`, then `finish_working_on_nodes()`.

---

## `art-struct/1.0` Spec Reference

All spatial coordinates (`bounds.x`, `bounds.y`, `bounds.w`, `bounds.h`, `horizonY`, `points[]`, `landmarks`) are normalized `[0.0, 1.0]` values relative to `frame.width × frame.height` (valid range `64..8192`).

- **`version`**: Always `"art-struct/1.0"`.
- **`seed`** (`uint32`): Pins all deterministic brush grain & dab jitter so re-compiling produces identical output.
- **`rev`** (`int`): Incremented on every patch; pass as `baseRev` in `art_struct_patch`.
- **`frame`**: `{ width, height, presetId?, projection ("aerial-perspective" | "one-point" | "two-point" | "orthographic"), horizonY, grain ("linen" | "paper" | "none"), bg }`.
- **`layout`**:
  - `planes[]`: Depth bands sorted by `z` (`{ id, z, baseValue, tempShift, ambientFog, fill }`).
  - `groups[]` & `actors[]`: `{ id, name, kind ("mass" | "actor"), planeId, z, bounds: { x, y, w, h }, shape ("ellipse" | "rect" | "polygon" | "path"), points?, pathD?, fill, fillRule? ("nonzero" | "evenodd"), stroke?, strokeWidth?, strokeLinecap? ("round" | "butt" | "square"), shadowFill, rimFill, valueRange: [minL, maxL], edge ("sfumato" | "soft" | "hard" | "lost-and-found"), contrastBudget, negativeSpaceBuffer, occludesAllowed?, landmarks? }`.
    - Optional actor `landmarks` (`"head"`, `"eyes"`, `"mouth"`, `"shoulders"`, `"hands"`) drive facial detail passes and vector targets.
  - `vectors[]`: `{ id, kind ("gaze" | "gesture" | "perspective"), from, to, weight }` where endpoints resolve `"actorId"`, `"actorId#landmark"`, or `"0.5,0.4"`.
- **`light`**: `{ sources: [{ id, kind ("key" | "fill" | "rim"), azimuthDeg (-360..360), elevationDeg (0..90), colorTempK (1800..12000), intensity (0..1), falloff }], ambientValue }`.
- **`medium`**: `{ style ("sfumato-oil" | "tenebrist-oil" | "gouache" | "ink-wash" | "painterly-vector" | "editorial-ink"), edgeBlurPx, brushScale }`.
  - Use `"editorial-ink"` + `fillRule: "evenodd"` (and/or `stroke` / `strokeWidth`) for crisp monochrome or spot-color ink illustrations without painterly gradients or vignette washes.
  - Pass `traceImagePath` (local PNG/JPEG/GIF) or `traceImageData` (base64/data URL) with optional `traceThreshold` (1–254, default 140) to `art_struct_create` to pixel-trace an existing line-art or silhouette reference into a validated, editable `"editorial-ink"` `art-struct/1.0` spec automatically.
- **`intent`**: `{ climaxNode, focalPriority?, narrativeBeat?, constraints: { enforceContrastHierarchy, enforceNegativeSpace, checkTangents, enforceDepthAttenuation } }`.

---

## Compositional Invariants (Strict Mode)

To eliminate muddy compositions or cluttered focal zones before rendering:
1. **Focal contrast lead**: `intent.climaxNode` must exceed every non-focal node's `contrastBudget` by at least `0.05`.
2. **Negative space clearance**: Other nodes must not overlap `climaxNode.bounds` padded by `negativeSpaceBuffer` unless `occludesAllowed: true` or behind `climaxNode.z - 2`.
3. **Clean references**: Every `planeId`, `climaxNode`, and vector endpoint (`from` / `to`) must resolve to valid IDs and `[0, 1]` coordinates.
4. **Tangents & depth**: Avoid placing edges within `0.006` of frame borders or `horizonY`, and keep background `ambientFog >= foreground.ambientFog` in `aerial-perspective`.
