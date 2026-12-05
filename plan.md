# weft — Bugs & UI Issues Fix Plan

Audit of `main` @ `09cd95c` (commits through `#167`). Previous `plan.md` PRs 1–16 were already implemented on `main` before this audit; the items below are **new or remaining bugs, UI problems, and regressions** verified on `09cd95c`.

**Baseline at `09cd95c`:**
- `go vet ./... && go test -race ./...`: **passed** (all 21 packages under `cmd/*` and `internal/*`).
- `desktop/` (`CGO_ENABLED=0 go test ./...`): **passed** (`desktop`, `desktop/nativerender`). CGO `go vet ./...` requires system `gtk+-3.0` / `webkit2gtk-4.0` dev headers on Linux.
- `npm run lint` (`52` modules + `ui/index.html` checks): **passed**.
- `npm run typecheck` (`tsc -p .`, `tsc -p test`, `svelte-check`): **passed** (0 errors, 0 warnings).
- `npm run build`: **passed**.
- `node --test test/unit.test.ts`: **passed** (`7/7`; full `npm test` Playwright suite not run).

**Rule:** Start each PR with a failing regression test (Playwright under `test/ui-*.test.ts` or Go tests), then land the fix.

Severity: **P1** = broken behaviour users hit · **P2** = visual / CSS / memory issues · **P3** = hardening / cleanup.

---

## PR 1 — P1 · Route all Undo/Redo buttons through `historyStep`

**Files:** `ui/src/editor/keyboard.ts` (`historyStep`, `sendNudges`), `ui/src/editor/chrome.ts` (`#rail` click handler), `ui/src/editor/index.ts`, `ui/src/components/HistoryPanel.svelte`, `ui/src/components/CommentsPanel.svelte`, `ui/src/components/comments/CommentThread.svelte`

**Problem**
- Keyboard `Ctrl+Z` / `Ctrl+Shift+Z` calls `historyStep("undo" | "redo")` (`ui/src/editor/keyboard.ts:26-48`), which:
  1. Flushes any debounced arrow-key nudges via `await sendNudges()` and calls `endNudgeSession()`,
  2. Serializes requests with `historyBusy` / `historyQueued` so rapid triggers don't race/overshoot, and
  3. Shows an agent toast (`Undid <agent>'s “…”` / `Redid <agent>'s “…”`) when stepping over an MCP edit.
- Every UI button bypasses `historyStep` and calls `api("POST", "/api/undo")` or `api("POST", "/api/redo")` directly:
  - Left rail Undo/Redo buttons (`ui/src/editor/chrome.ts:77-78`),
  - `"Undo"` action on the checkpoint-restore toast (`ui/src/components/HistoryPanel.svelte:38`),
  - `"Undo"` link inside comment change badges (`ui/src/components/comments/CommentThread.svelte:48`),
  - Orphan `"Restore"` button (`ui/src/components/CommentsPanel.svelte:17-20`).
- **Impact:** Nudging a layer with arrow keys and clicking the rail Undo button within `100ms` (`NUDGE_SEND_MS`) undoes the *previous* step first and then commits the queued nudge on top; clicking Undo on an agent edit gives no agent attribution toast; double-clicking fires parallel racing POSTs.

**Fix**
1. Export `historyStep` from `ui/src/editor/keyboard.ts` and expose `weft.historyStep(kind)` (or `weft.undo()` / `weft.redo()`) on `window.weft`.
2. Replace the four direct `api("POST", "/api/undo" | "/api/redo")` calls with `historyStep(...)`.
3. Add a Playwright test in `test/ui-interactions.test.ts` verifying rail Undo flushes pending arrow-key nudges and shows the agent-undo toast.

---

## PR 2 — P1 · Comments panel & thread popover bugs (false "Restore", error handling, overflow/clipping, accessibility)

**Files:** `ui/src/components/CommentsPanel.svelte`, `ui/src/components/comments/CommentThread.svelte`, `ui/src/editor/comments.ts` (`measureThreadPos`), `ui/index.html`

**Problem**
1. **Misleading orphan `"Restore"` (`CommentsPanel.svelte:17-20,35`):** `restoreOrphan` unconditionally runs `api("POST", "/api/undo")` without checking whether the layer was deleted in the current history step (`hist.cursor`). When later edits sit on top of the deletion (common when agents keep building after deleting a layer), clicking `"Restore"` on `"Deleted · Restore"` silently undoes the latest unrelated edit while leaving the layer deleted.
2. **Thread popover closes on failed API calls & lacks double-click guards (`CommentThread.svelte:41-49,66,69,92`):**
   - `act("resolve")` (`line 44`) and `act("delete")` (`line 46`) call `weft.closeCommentThread()` even when `api(...)` returns `null` (offline, 409 project mismatch, server error), hiding the thread with no indication that the operation failed.
   - `act` has no in-flight guard (`acting`), so double-clicking Resolve/Reopen/Delete/Jump/Undo sends duplicate requests.
   - The Send button (`line 92`) lacks `disabled={sending}`, giving no visual busy state while submitting.
3. **Popover clipping & narrow-stage overflow (`ui/src/editor/comments.ts:33-44`, `ui/index.html:1262-1266`):**
   - `#comment-thread` has `width: 360px` (no `max-width`) and `max-height: 460px`, while `measureThreadPos` clamps `left = Math.max(16, Math.min(w - 376, r.x + 18))` and `top = Math.max(16, Math.min(h - 360, r.y + 18))`.
   - On stages narrower than `392px`, `w - 376 < 16` pushes the popover off the right edge.
   - On taller threads (`361px–460px`), clamping `top` to `h - 360` lets the composer & Send button extend up to `100px` below `#stage`, where `#stage { overflow: hidden }` clips them off.
4. **Keyboard inaccessibility (`CommentsPanel.svelte:29-35`):** `#162` changed `.cmt-row` from `<button>` to a clickable `<div onclick={...}>` with a nested `<button class="cmt-restore">`, making comment rows unreachable via keyboard (`Tab` / `Enter`).

**Fix**
1. Only allow `restoreOrphan` to trigger Undo when the orphaned layer was removed at `hist.cursor` (matching `c.deletedInStep` / top entry), or jump to `deletedInStep - 1` with confirmation when newer steps exist; hide `"Restore"` when the deletion step is no longer in history.
2. Check truthy `await api(...)` results in `CommentThread.svelte` before closing, guard `act()` with an in-flight lock, and add `disabled={sending}` on `[data-ct="send"]`.
3. Add `max-width: calc(100% - 32px)` to `#comment-thread`, and update `measureThreadPos` to clamp against the actual measured width/height (falling back to `460px` max height and flipping above the pin when near the bottom).
4. Give `.cmt-row` proper keyboard activation (`role="button"`, `tabindex="0"`, `Enter`/`Space` handling, or restructure so the row toggle and `"Restore"` are sibling interactive controls).
5. Add Playwright tests covering failed resolve/delete keeping the popover open, bottom-edge popover positioning, and orphan Restore gating.

---

## PR 3 — P1 · History panel: lost checkpoint name on failure & unguarded `jump` / `undoAgentRun`

**Files:** `ui/src/components/HistoryPanel.svelte`

**Problem**
1. **`saveCheckpoint` clears input before the request succeeds (`HistoryPanel.svelte:26-31`):** Line 28 sets `naming = false` before `await api("POST", "/api/checkpoints", { name })`. If the save fails (`!cp`), the input closes and the user loses what they typed.
2. **Double-click races on `jump` and `undoAgentRun` (`HistoryPanel.svelte:184-188`):** `restore(c)` guards double-clicks with `let restoring = false` (`line 32`), whereas `undoAgentRun()` and `jump(i)` have no in-flight lock. Double-clicking `"Undo …'s last run"` fires two `POST /api/history/undo-agent-run` calls and undoes two separate runs.

**Fix**
1. Keep `naming = true` (and disable the Save button with a `saving` flag) until `api("POST", "/api/checkpoints", { name })` returns truthy.
2. Add an in-flight guard (`jumping` / `reverting`) for `jump(i)` and `undoAgentRun()`.
3. Add a Playwright test for failed checkpoint creation preserving the input and double-click `undo-agent` running only once.

---

## PR 4 — P1 · Inspector: Root CSS apply collapses panel, wrong Escape prompt on Text, async image target drift

**Files:** `ui/src/editor/inspector.ts`, `ui/src/components/inspector/Inspector.svelte`, `ui/src/components/inspector/PagePanel.svelte`, `ui/src/components/inspector/NodePanel.svelte`

**Problem**
1. **Applying Root CSS closes the CSS editor (`inspector.ts:62`, `Inspector.svelte:19-24`, `PagePanel.svelte:22`):** `applyRootCssText` calls `renderInspector(true)`, which increments `forced` (`Inspector.svelte:19`). That changes `#key key` (`${forced}:page`), remounting `PagePanel` and resetting `let cssOpen = $state(false)` (`PagePanel.svelte:22`) — collapsing the `#root-css` editor on every `Apply root CSS` / `Ctrl+Enter`.
2. **Escape in a Text layer's textarea asks `"Discard your changes to this CSS?"` (`inspector.ts:421-433`, `NodePanel.svelte:139`):**
   - `inspectorKeydown` (`line 422`) runs the `"Discard your changes to this CSS?"` confirmation on *any* `textarea` whose value changed, including `<textarea class="code text" data-field="text">` in `NodePanel.svelte:139`.
   - Also, committing `#css-json` or `#root-css` via `Ctrl+Enter` (`inspector.ts:392-401`) does not update `fieldOwner.get(t).initial`; once `applyRootCssText` stops remounting `PagePanel`, pressing `Escape` right after applying will falsely ask to discard already-saved CSS.
3. **`img-file` upload and `fetch-image-url` use live `ed.sel` instead of captured owner (`inspector.ts:316-320,487`):** Both read `ed.sel` after the file dialog or URL prompt resolves, rather than capturing `{ id: ed.sel, project: ed.S?.id }` before opening the picker/prompt. Switching selection/project meanwhile replaces the wrong layer.

**Fix**
1. Lift `cssOpen` into persistent state (matching `ed.cssJsonOpen`) or skip forced remount in `applyRootCssText` while refreshing `fieldOwner.initial` on `#css-json` / `#root-css` apply.
2. Scope the CSS discard prompt to `#css-json` and `#root-css` (or show `"Discard your changes to this text?"` for `data-field="text"`).
3. Capture `targetId` and `projectId` at trigger time in `img-file` and `fetch-image-url`, aborting or targeting the captured node if selection moved.
4. Add Playwright tests in `test/ui-interactions.test.ts`.

---

## PR 5 — P1 · Exported `tokens.css` & `components.css` rewrite asset URLs with wrong relative path

**Files:** `internal/export/export.go` (`projectEntries`, lines `1897-1943`)

**Problem**
- `projectEntries` writes HTML screens (`<pageDir>/<slug>.html`) and JSX components (`components/<Comp>.jsx`) one folder deep, while `tokens.css` and `components.css` live at the **root** of the ZIP archive and git checkpoint repo (`Name: "tokens.css"`, `Name: "components.css"`).
- Uploaded fonts in `tokens.css` account for this (`filesBase := "fonts"` at `export.go:1899`), producing `url('fonts/...')`.
- However, at `export.go:1934-1943`, `assetURLRe.ReplaceAllStringFunc(...)` rewrites `/api/assets/<file>` to `../assets/<file>` (`return sub[1] + "../assets/" + sub[2]`) on **every** `IsText` entry — including `tokens.css` and `components.css`.
- Because browser CSS resolves relative URLs against the stylesheet location (`tokens.css` / `components.css` at root), `../assets/<file>` resolves **outside** the exported bundle / GitHub repo root, breaking any `background-image: url(/api/assets/...)` on layers (emitted into `components.css`) or Root CSS variables (`tokens.css`).

**Fix**
1. Choose the replacement prefix by entry depth: `assets/${2}` when `!strings.Contains(entries[i].Name, "/")` (`tokens.css`, `components.css`), and `../assets/${2}` for one-level-deep files (`<page>/<screen>.html`, `components/<Comp>.jsx`).
2. Add a regression test in `test/export.test.ts` with a layer using `backgroundImage: url(/api/assets/...)` and Root CSS referencing `/api/assets/...`, asserting `components.css` / `tokens.css` use `assets/<file>` while `<page>/<screen>.html` uses `../assets/<file>`.

---

## PR 6 — P2 · Visual & CSS regressions from recent canvas/comments polish (`#157`, `#162`)

**Files:** `ui/src/components/CommentsPanel.svelte`, `ui/index.html`, `ui/src/editor/render.ts`

**Problem**
1. **Comments panel `--who` undefined fallback & resolved-row specificity (`CommentsPanel.svelte:30,44`, `ui/index.html:1327-1328`):**
   - `CommentsPanel.svelte:30` sets `--who:${r.reply.color}` only when `r.reply.color` is non-empty, and `.cmt-row` sets no fallback `--who` (unlike `.hist-run { --who: var(--ink); }` at `ui/index.html:1077`). When `reply.color` is empty (older comments or uncolored agent replies), `.cmt-msg.reply.agent .cmt-reply-who { color: color-mix(in srgb, var(--who) 85%, #000); }` (`line 1327`) becomes IACVT and degrades to muted `--text-2` instead of `--agent-strong`.
   - In the **Resolved** tab, `.cmt-msg.reply.agent .cmt-reply-who` (specificity `(0,4,0)`) overrides `.cmt-row.resolved .cmt-reply-who` (`(0,3,0)` at `line 1328`), leaving agent names brightly colored inside otherwise muted resolved rows.
2. **`.agent-dots` strip clips above `#stage` near the top viewport edge (`render.ts:565-575`):**
   - `.agent-dots` is positioned at `y: Math.round(ab.r.y - yOffset)` (`18–37px` above the artboard). Because `#stage` has `overflow: hidden`, when an artboard's top sits within `0..yOffset` of the stage top, the dot strip is clipped invisibly outside `#stage`.
   *(Note: keeping `#empty-onboarding` hidden without a ghost card on pre-layer MCP calls is intentional per `#157` and pinned by Playwright test `progressive MCP agent loading`.)*

**Fix**
1. Default `--who: var(--agent-strong)` on `.cmt-row` (and `var(--who, var(--agent-strong))` fallback), and match specificity on `.cmt-row.resolved .cmt-msg.reply.agent .cmt-reply-who` so resolved rows mute uniformly.
2. Clamp `.agent-dots` `y` inside the visible top bound (`y = 4`) when `ab.r.y - yOffset < 4` while the artboard remains visible.

---

## PR 7 — P2/P3 · Checkpoint blob cache memory bloat, native renderer leak, and desktop `PORT` validation

**Files:** `internal/checkpoint/checkpoint.go` (`blobsLocked`, lines `540-546`), `desktop/nativerender/page_cgo.go` (`wait`, lines `76-87`), `desktop/nativerender/page_windows.go` (`cdp`, lines `410-420`), `desktop/app.go` (`lines 251-255`)

**Problem**
1. **`blobCache` pins multi-MB asset/font files in RAM (`checkpoint.go:541-546,801-821`):** Commit `#159` now passes binary `assets/*` (up to `25 MB` each) and uploaded `fonts/*` through `blobsLocked` on every checkpoint. `blobsLocked` stores the entire raw content string (`texts[idx]`) as a map key in `r.blobCache` (`blobCacheCap = 50_000`), potentially holding hundreds of MB of duplicate binary files in memory across commits.
2. **Native renderer callback leak on timeout/cancel (`page_cgo.go:42-49,76-87`, `page_windows.go:412-419`):** On `<-ctx.Done()` or `<-t.C`, `wait` and `cdp` return without deleting `id` from `calls` (`page_cgo.go`) or `pg.pending` (`page_windows.go`), leaking map entries and buffered channels if WebKit/WebView2 never calls back.
3. **Desktop invalid `PORT` fallback (`desktop/app.go:251-255`):** Unlike `cmd/weft/main.go` (fixed in PR 6 to fail fast), `desktop/app.go` still silently ignores invalid or out-of-range `PORT` env values (`p, err := strconv.Atoi(rawPort)`) and falls back to `3000`.

**Fix**
1. Skip caching in `r.blobCache` when `len(texts[idx]) > 64*1024`.
2. Delete pending callback `id` on timeout/context cancellation in `page_cgo.go` and `page_windows.go`.
3. Validate `PORT` (`0..65535`) in `desktop/app.go` matching `cmd/weft/main.go`.

---

## Order and dependencies

| PR | Priority | Depends on | Size | Status |
| --- | --- | --- | --- | --- |
| 1 Serialized Undo/Redo across UI | P1 | — | S | Done |
| 2 Comments panel & thread popover | P1 | 1 (`CommentThread` / `CommentsPanel` undo) | M | Done |
| 3 History panel checkpoint/double-click | P1 | — | S | Done |
| 4 Inspector CSS/Text/Image fixes | P1 | — | S–M | Done |
| 5 Export `tokens.css`/`components.css` assets | P1 | — | S | Done |
| 6 Canvas/Comments visual & CSS polish | P2 | 2 (comments row styling) | S | Done |
| 7 Blob cache cap, native render leak, desktop `PORT` | P2/P3 | — | S | Done |
