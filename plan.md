# weft — PDF Export & Windows Performance Plan

Execution log and benchmark comparison across PRs 1–4 on `main` (building on `#181`–`#184`, verified on Windows `weft.exe` with Go `1.27.4`, Wails `v2.17.1`, `go-webview2 v1.0.22`).

**Prior milestones (`#181`–`#184`):**
- **`#181`** — UI, export CSS asset path, blob cache cap, native renderer timeout leak, and desktop `PORT` fixes.
- **`#182`** — Coalesced once-per-frame presence overlay updates (`ui/src/editor/render.ts`, `ui/src/editor/sync.ts`).
- **`#183`** — Streaming multi-core `pdfutil.ImageWriter`, direct `RGBA`/`NRGBA` pixel reading, opaque soft-mask omission, and true `2×` zoomed capture (`renderer.ImageCapturer` in `desktop/nativerender/page_cgo.go`).
- **`#184`** — Vector PDF printing from built-in desktop engines: `PDFPrinter.PrintPDF` (`Page.printToPDF`) on Windows WebView2 (`desktop/nativerender/page_windows.go`) and `SheetPrinter` + `pdfutil.Merge` on Linux/macOS.

---

## Verified Windows `weft.exe` Benchmark (6-artboard Netflix project)

| Metric | Pre-`#183`/`#184` Baseline | Post-PR 1–4 (`weft.exe`) | Change |
| --- | --- | --- | --- |
| Idle footprint (`7` procs: `weft.exe` + MainUI) | `458.9 MB` WS / `362.0 MB` Priv | `355.5 MB` WS / `371.4 MB` Priv | `—` |
| Cold `get_screenshot` (spawns `RenderHost`) | `2,842.7 ms` · `812.5 MB` WS | `2,028.9 ms` · `694.4 MB` WS | `-28.6%` time |
| Warm `get_screenshot` (artboard switch) | `1,660.4 ms` | `1,212.5 ms` | `-27.0%` time |
| `audit_artboard` (6 artboards) | `435.4 ms` | `461.4–636.2 ms` | `~` |
| Project PDF export (`scope=project`, 6 pages) | `9,970.9 ms` (raster fallback) | `549.5–552.7 ms` (`791 KB`, vector `/Font`) | **`18.0×` faster** |
| Peak RAM during PDF export | `1,341.4 MB` WS / `1,333.4 MB` Priv | `793.3–831.4 MB` WS / `848.6–871.3 MB` Priv | **`-38%` WS / `-35%` Priv** |
| Project PNG export (`scope=project`, 6 pages) | — | `6,823.6 ms` (`612 KB` ZIP) | Native WebView2 PNG |
| `RenderHost` RAM 6.5s after heavy export | Held full `~1.33 GB` (`15m` idle) | `659.1 MB` WS / `551.2 MB` Priv (`139 MB` max subproc), full teardown at `2m` | **`-320 MB` Priv** in 5s; full reclaim at `2m` |
| `fit-content` `1440×2073` PDF page box | Clipped to `900px` (`675pt` height) | `1080 × 1554.75pt` (`0 1.17 1080 1555.92`) | Unclipped full height |

---

## Status Summary

| PR | Priority | Status | Details |
| --- | --- | --- | --- |
| 1 Fix `fit-content` PDF page dimensions | P1 | **Merged (#185, `3c77e8b`)** | Resolved true DOM box (`MeasureArtboard` / `renderedRects`) for non-`px` artboards across `PrintHTMLWithSizes`, `SheetPrinter`, `PDFPrinter`, `MaxPDFSide`, and raster fallback |
| 2 Vector PDF progress & large-project batching | P2 | **Merged (#186, `25c0824`)** | Added `PrintPDFProgress`, batched vector `PrintPDF` (`maxPDFPrintBatch = 8`) + `pdfutil.Merge` + `FitPages`, and live `0..N` progress reporting |
| 3 Trim Windows `RenderHost` idle RAM & lifetime | P2 | **Merged (#187, `4856742`)** | Added `MemoryHintPage` (`ICoreWebView2_19` `LOW`/`NORMAL` after 5s idle), `2m` native idle lifetime, WebView2 background trim flags, and synchronous `weft-render-*` profile cleanup |
| 4 Windows build reconciliation, viewport cache & benchmark | P2 | **Done (this PR)** | Reconciled `desktop/build.mjs` & `desktop/sync-assets.mjs` for Windows, cached unchanged `SetViewport` dimensions in `page_windows.go`, evaluated `FastCapturer` (reverted after A/B profiling showed `optimizeForSpeed` + pure-Go `recompressPNG` was 11% slower and 18% larger on WebView2: `7.57s`/`723 KB` vs `6.82s`/`612 KB`), rebuilt `weft.exe`, and recorded post-`#184` benchmarks |
