# Weft UI Bug Fix Plan (Split by PR)

Each PR below groups related, verified UI bugs into an independently testable, shippable slice. Every PR ends with `npm run build`, `npm run typecheck`, `npm run lint`, and targeted browser/Go tests.

---

## PR 1 — Canvas Overlays, `TopTools`, `#stage` Chrome & Layout Polish

**Goal:** Fix broken popovers/tooltips, dark-stage contrast drops on tool switch, overlay z-index collisions, and header/menu clipping.

### Scope
1. **`TopTools` clipped dropdown menus & tooltips (`ui/index.html`, `ui/src/components/TopTools.svelte`)**
   - Move `.tt-menu` and `.tt-tip` outside `#top-tools` (which has `transform: translateX(-50%)` and `overflow: hidden` at `z-index: 16`) via portal/mount in `#stage` or `#app`, or remove `transform`/`overflow: hidden` from `.top-tools.selection-pill` (`justify-content: center` flex wrapper) so `position: fixed` menus/tooltips align to viewport coordinates and stack cleanly at `z-index: 60–70`.
2. **`TopTools` stale `fullW` & compact folding (`ui/src/components/TopTools.svelte`)**
   - Always measure unconstrained width accurately across selection changes (e.g. measure group widths directly or keep an un-collapsed measurement pass) instead of `if (!compact) fullW = row.scrollWidth;`, and avoid one-frame overflow clipping when unfolding.
3. **`setTool` wiping `#stage` state classes (`ui/src/editor/selection.ts:240`)**
   - Replace `stage.className = \`tool-\${t}\`` with removing only existing `tool-*` classes and adding `tool-${t}`, preserving `stage-dark`, `following`, `pan-ready`, `panning`, and `drop-imgs`.
4. **Comment pins & overlay stacking (`ui/index.html`)**
   - Raise `#comment-pins` above `#parent-box`, `#sel-box`, `#guides-overlay`, and `#vector-overlay` (`z-index: 16`) so selection boxes and `::before` resize grips do not block or visually bury active comment pins.
5. **`#collapsed-ui` vs `#top-tools` overlap (`ui/index.html`)**
   - Ensure `#app.ui-hidden.has-sel #top-tools` clears `#collapsed-ui` (e.g., constrain stage offset / dynamic horizontal clamping or shift pill below/right of `#collapsed-ui` on narrow viewports).
6. **`#export-menu` viewport clipping & stale open state (`ui/index.html`, `ui/src/editor/tabs.ts`, `ui/src/editor/dashboard.ts`)**
   - Add `max-height: calc(100vh - 16px); overflow-y: auto` to `#export-menu`.
   - Call `openExportMenu(false)` inside `goHome`, `openDesignSystemTab`, `activateTab`, and `openDashboard`.
7. **`RightHead` narrow overflow & wrong Preview hint (`ui/src/components/RightHead.svelte`, `ui/index.html`)**
   - Add `overflow: hidden` to `.right-id` and allow `.type-pill` / `.mcp-badge` graceful shrinking or truncation so `.right-title` doesn't collapse onto `.right-acts` at `<= 900px`.
   - Update Preview button shortcut label from `(P)` to `(Shift+P)`.
8. **`#toast` overflow & hidden focusability (`ui/index.html`, `ui/src/components/Toast.svelte`, `ui/src/editor/core.ts`)**
   - Cap `#toast` at `max-width: calc(100vw - 32px)` with ellipsis/wrap support, and set `inert` / `hidden` when inactive so `.toast-act` is excluded from keyboard Tab order once dismissed.
9. **Header tooltips & dead `#stage` / `#hud-fit` cleanup (`ui/src/components/canvas/Crumbs.svelte`, `ui/index.html`, `ui/src/editor/chrome.ts`)**
   - Expose dynamic `title` tooltips containing full project/page/artboard names when truncated (`#project-name`, `#crumb-page`, `#crumb-ab`, `#collapsed-project-name`, `#collapsed-page-name`), fix `.agent-cursor-tag` `overflow: hidden` wrapping, remove dead `@container hud` CSS targeting retired `#stage-hud`, and remove the duplicate `#hud-fit` click listener in `chrome.ts`.

### Verification
- Browser tests checking `.menu.tt-menu` & `.tt-tip` visibility/bounding boxes inside compact `#top-tools`, `setTool` preserving `stage-dark` and `following`, pin clickability while layer is selected, `#export-menu` scroll & close on Home/tab switch, and dismissed `#toast` button non-focusability.

---

## PR 2 — Navigation, Tabs, Settings, Workspace Switching & `DesignSystemView` Races

**Goal:** Eliminate cross-page/cross-workspace state leaks, loading-screen deadlocks, focus/modal shortcut bugs, and `Design.md` save races.

### Scope
1. **Desktop `WorkspacePicker` vs `SettingsModal` (`ui/src/editor/workspace.ts`, `ui/index.html`)**
   - Close/hide `WorkspacePicker` when opening Settings (or temporarily allow Settings above `#workspace-picker` and return cleanly when `needsWorkspace` is true).
2. **Workspace switch cache invalidation (`ui/src/editor/workspace.ts`, `ui/src/editor/illustrations.ts`, `ui/src/editor/sync.ts`)**
   - Call `invalidateIllustrationsCatalog()` and dispatch `"design-docs"` and `"illustrations"` events in `handleWorkspaceChanged` (and `applyDesktopSnapshot` when workspace changes) so `DesignSystemView`, `ThemePanel`, and `DashIllustrations`/`IllustrationsPanel` refresh for the new folder.
3. **Page switching selection/edit/vector leak (`ui/src/editor/sync.ts`, `ui/src/editor/render.ts`, `ui/src/editor/vector/edit.ts`)**
   - On page/project change (`viewKey() !== prevKey`), finish/abort active text editing (`finishEdit(true)` or cancel cleanly if cross-project), clear `ed.multi`, `ed.pendingMulti`, `ed.pendingSel` (unless verified inside current page `S.rootId`), and exit `ed.vectorEdit` + clear vector overlay.
   - Guard node checks in `render()` so stale selection IDs from another page cannot survive a page switch.
4. **Browser tab-back `#loading-screen` hang & concurrent `closeTab` lock (`ui/src/editor/tabs.ts`, `ui/src/editor/core.ts`)**
   - In `activateTab`, when switching back to `id === ed.S?.id` while an earlier switch (`pendingProjectLoadId`) is still pending, cancel/clear `pendingProjectLoadId` and loading state cleanly instead of leaving `#loading-screen` blocking for 8 seconds.
   - Serialize or queue `closeTab`'s follow-up `activateTab(next)` so closing the active tab during an in-flight switch still activates `next`.
5. **Closing Design System while Settings is active (`ui/src/editor/tabs.ts`, `ui/src/editor/workspace.ts`)**
   - Update `settingsReturnTo` when `closeDesignSystemTab()` closes the background Design System tab while Settings is open, so closing Settings returns to Home (or active project) as expected.
6. **Non-reactive `publicOrigin()` in `SettingsModal` (`ui/src/lib/desktop.ts`, `ui/src/components/settings/SettingsModal.svelte`)**
   - Listen to `"workspace"` / runtime-ready events or back `runtimePublicUrl` with reactive state so `mcpUrl` in `SettingsModal` updates immediately once desktop runtime port/URL resolves.
7. **Keyboard shortcut propagation in Modals (`ui/src/components/settings/SettingsModal.svelte`, `ui/src/components/CommandPalette.svelte`, `ui/src/editor/keyboard.ts`)**
   - Only `stopPropagation()` for keys handled inside `SettingsModal` (allowing `Ctrl+W` and `Ctrl+Tab`/`Ctrl+1..9` through), allow `Ctrl+K` in `CommandPalette` to toggle `#cmdk` closed, and gate global navigation/panel shortcuts in `keyboard.ts` behind `!dashModal.hidden`.
8. **`DesignSystemView` concurrent save race (`ui/src/components/DesignSystemView.svelte`)**
   - Await or track the active save promise (`inFlightSave`) and verify `activeId === savingDocId` before applying `PUT` response fields (`savedDoc`, `draftName`, `draftContent`), and abort `openDoc` if validation/save fails cleanly.

### Verification
- Browser tests for multi-select + vector edit + text edit across Page 1 → Page 2 switch, quick tab A → B → A click without stuck loading overlay, closing Design System tab behind Settings, WorkspacePicker → Settings visibility, and rapid blur + switch in `DesignSystemView`.

---

## PR 3 — Canvas Pointer, Resize, Guides & Vector Tool Reliability

**Goal:** Fix coordinate corruptions, unreachable marquee paths, listener leaks on `blur`, and vector edit edge cases.

### Scope
1. **Left/Top resize grips clamping past `1px` (`ui/src/editor/drag.ts:900-909`)**
   - Compute `rawX`/`rawY` from anchored opposite edges (`anchorRight - newW`, `anchorBottom - newH`) whenever `edges.left` or `edges.top` resizes so hitting `1px` min-size never shifts the opposite edge.
2. **Shift aspect-ratio resize vs snap guides (`ui/src/editor/drag.ts:954-986`)**
   - Re-evaluate/clear snap lines and recompute Alt distance guides after `lockedH` / `op.y` aspect-ratio override.
3. **Reachable `Shift+marquee` inside unselected artboard background (`ui/src/editor/pointer.ts:147-153`)**
   - Check `artboardBackground` (`startMarquee`) before single-click `e.shiftKey` `toggleSelected(target)` so `Shift+drag` from an artboard's empty background adds covered children to the selection.
4. **`dblclick` overlay exclusions & scrollable popover `wheel` isolation (`ui/src/editor/pointer.ts`, `ui/src/editor/view.ts`, `ui/src/editor/comments.ts`, `ui/src/editor/chrome.ts`)**
   - Match `dblclick` exclusions with `pointerdown` (`#show-ui, .ab-label, #comment-thread, #comment-pins`).
   - Stop `wheel` propagation inside `#comment-thread` and `#collapsed-page-menu` (or bail out in `view.ts`'s `stage` wheel listener when inside scrollable UI popovers).
5. **Listener/gesture cleanup on window `blur` (`ui/src/editor/drag.ts`, `ui/src/editor/pointer.ts`, `ui/src/editor/draw.ts`, `ui/src/editor/view.ts`)**
   - Ensure active `AbortController`s or cleanup hooks tear down `handleDown` grip listeners, `startMarquee`, `startCreate`, and `startPan` cleanly on `window` `blur` (and when `buttons === 0` after missed `pointerup`).
6. **Minimum `1px` clamp for Snap 8px draw & safe `startEdit`/`finishEdit` (`ui/src/editor/draw.ts`, `ui/src/editor/selection.ts`)**
   - Clamp snapped frame/rect width and height in `draw.ts` with `Math.max(GRID, ...)` or `Math.max(1, ...)` so narrow drags don't create `0px` layers.
   - Re-query `elOf(id)` *after* `select(id)` (and flush `pendingEdit` after `render()`) in `startEdit`, and handle failed `patch(id, { text })` in `finishEdit` with rollback/`render()`.
7. **`nudge` `moveEpoch` sync & SSE `focus` ordering (`ui/src/editor/keyboard.ts`, `ui/src/editor/inspector.ts`, `ui/src/editor/guides.ts`, `ui/src/editor/sync.ts`)**
   - Increment `ed.moveEpoch` on Inspector style commits, Align/Distribute/Tidy (`runAlignAction`), and SSE `patch`/`state` updates (plus clear nudge state on page switch).
   - Enqueue SSE `focus` handlers on `syncChain` (`serially`) so focuses triggered right after layer creation see the updated `ed.S` and DOM.
8. **Guides SVG `offsetParent`, mixed-parent alignment, & Alt vector guard (`ui/src/editor/guides.ts`)**
   - Walk up actual containing block for `<svg>` (which lacks `offsetParent`), convert mixed-parent items into a shared ancestor/stage space (or disable `scope="parent"` across mixed parents), and skip idle Alt-distance guides when `ed.vectorEdit` is active.
9. **Vector tool `setPointerCapture` safety & `<svg>` `overflow` cleanup (`ui/src/editor/vector/edit.ts`, `ui/src/editor/vector/pen.ts`, `ui/src/editor/vector/pencil.ts`, `ui/src/editor/selection.ts`)**
   - Wrap `stage.setPointerCapture(e.pointerId)` in `try/catch` before setting drag state, exit vector edit even if `shapeId` is clicked in Layers while active, and `markStale(elOf(ve.svgId))` / restore `overflow` on exit.

### Verification
- Browser interaction tests for dragging left/top resize handle past 0px, `Shift+marquee` inside an unselected artboard, scrolling inside `#comment-thread`, `Escape`/blur mid-resize & mid-marquee, Snap 8px small drag clamping, nudge immediately after Inspector X edit, and Pen/VectorEdit with failed `setPointerCapture`.

---

## PR 4 — Inspector Controls, `ThemePanel`, `CommentsPanel`, Shaders & `WeftRootCss`

**Goal:** Fix Inspector draft/cancel/class-override fidelity, `ThemePanel` destructive CSS apply & popovers, `CommentsPanel` filter lock, and CSS/gradient/export edge cases.

### Scope
1. **`Escape` cancel in composite Svelte inspector inputs (`ui/src/editor/inspector.ts`, `ui/src/components/inspector/{BorderSection,ShadowsSection,SidesFields,FilterSection,FxColor,FillsSection,TextSection}.svelte`)**
   - Guard Svelte `onchange` handlers against `Escape` cancellation (e.g., reset input `.value` on `Escape` `keydown` before `blur()` or expose a shared `isCancelling(el)` helper via `window.weft` so composite inputs revert instead of dispatching synthetic hidden-input saves).
2. **Explicit shared-class overrides (`ui/src/components/inspector/NodePanel.svelte`, `ui/src/lib/layoutfx.ts`)**
   - Unchecking "Clip content" when a class defines `overflow: hidden`/`clip` writes `overflow: "visible"` instead of `null`; selecting `"nowrap"` when a class defines `flexWrap: "wrap"` writes `"nowrap"`; `sizeStyles` checks `fromClasses` to emit `"auto"` / `"0 1 auto"` / `"auto"` overrides instead of `null`.
3. **`FillsSection` preserving `imageDraftIdx` & gradient popover during edits (`ui/src/components/inspector/FillsSection.svelte`)**
   - Key transient UI state (`openSettingsIdx`, `imageDraftIdx`) on layer identity (`{#key key}` in `Inspector.svelte` already remounts across selection changes) instead of wiping them on every `styles` patch.
4. **Inspector invalid input resets (`TextSection.svelte`, `ColorPopover.svelte`, `inspector.ts`)**
   - Reset `e.currentTarget.value` on invalid underline/stroke/text-shadow lengths in `TextSection`, force DOM value sync on invalid hex input in `ColorPopover`, and reject non-numeric opacity input cleanly instead of defaulting `"abc"` to `100%`.
5. **`ThemePanel` raw CSS deletion & popover lifecycle (`ui/src/components/ThemePanel.svelte`)**
   - Fix `refresh()` to always preserve full `rootCss` + `definedClasses` (even during multi-selection), send `{ css: textarea.value, replace: true }` in `applyRawCss`, and close `activeColor` when the active project changes or the token disappears/filters out.
6. **`CommentsPanel` stuck `authorFilter` (`ui/src/components/CommentsPanel.svelte`)**
   - Add an `$effect` resetting `authorFilter = "all"` whenever `authors.length <= 1` or the selected author is no longer in `authors`.
7. **`WeftRootCss` parser, base selector cascade, and `@media` container scoping (`ui/src/lib/root-css.ts`)**
   - Respect quoted strings (`"..."`, `'...'`) and `url(...)` parentheses inside `parseBlock` so SVG data URIs don't split declarations.
   - Classify comma-grouped pure class selectors (e.g. `.btn, .cta`) in `isBase` so they stay in base precedence below layer rules.
   - Avoid broken `@container ... { #world { ... } }` emission on `#world` and only attach `container-type: inline-size` cleanly where artboard sizing isn't collapsed to `0px`.
8. **Filters, gradients, shaders, icons & desktop ZIP parity (`ui/src/lib/cssfx.ts`, `ui/src/components/inspector/FillsSection.svelte`, `ui/src/editor/vector/paint-defs.ts`, `ui/src/lib/shaders/runtime.ts`, `ui/src/components/IllustrationsPanel.svelte`, `ui/src/lib/desktop.ts`, `desktop/...`)**
   - Preserve non-`px` length units in `parseFilterProp`/`formatFilterEntry` (or convert accurately using unit context).
   - Keep gradient preview stop ordering aligned with serialized CSS stops (or normalize stops consistently).
   - Fix `angleFromLinearAttrs` SVG default (`y2 = "0%"`, matched coordinate units).
   - Include `item.node.styles?.color` in `ShaderCompositor.drawAll`'s `srcSigCheck`.
   - Use `SVG_TAGS` ancestor resolution in `IllustrationsPanel.svelte` (`insert`), and wire `includeShaders` into `DesktopApp.SaveZipExport`.

### Verification
- Unit tests (`test/unit.test.ts`, `test/vector.test.ts`, `test/export.test.ts`) for `WeftRootCss` data URIs/comma classes, `parseFilterProp` units, `sizeStyles` class overrides, and `angleFromLinearAttrs`.
- Browser tests (`test/ui-inspector` / `test/ui-interactions.test.ts`) for `Escape` cancel on Border/Shadow/Text/Fills inputs, `FillsSection` Image draft persistence, `ThemePanel` multi-select + raw CSS delete (`replace: true`), and `CommentsPanel` author filter reset.
