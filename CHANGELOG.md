# Changelog

## v0.6.2 — January 2027

### See what your agent does
- **Every step (`#331`):** Steps in a row are one line, such as "Ran 3 commands, read a file". It opens to each step with its input, its output and the picture the agent looked at.
- **Work in the background (`#332`):** Subagents and background commands stand in one list above the message box. A click opens one in a tab, with its live output or its report. The agent goes on by itself when one ends.
- **Memory (`#336`):** What an agent reads from or saves to its memory is a step of its own.
- **The end of a thread (`#336`, `#337`):** The next step in git (commit, push or pull request) stands under the thread on the desktop. The phone shows the changed lines, and gathers pull requests, plans and reports.

### Messages
- **Messages wait by default (`#334`):** While an agent works, a new message is queued. Its menu has Send immediately, Steer (desktop, where the agent can), Edit, Copy and Don't send.
- **Forms (`#330`):** An agent can ask with a form, and take a message in the middle of its turn where it supports that.

### Canvas and design
- **Ideas on the canvas (`#334`):** An agent can draw a mockup as artboards, one for each idea. **Build this** sends one back to the agent.
- **Variations (`#330`):** Switch between versions of a part of a page that are real code.
- **Marks (`#330`):** Write a note on each mark, sketch on a marked area, and hold `Alt` to see distances.
- **Motion (`#330`):** An agent can look at how a page moves, also slowed down and with reduced motion.
- **One continuous surface (`#333`):** Panes, tabs and choices glide instead of jumping. With "reduce motion" on the computer, nothing glides.
- **Compare works again (`#335`):** It comes after a turn that changed a page, and its "Diff" is one clear picture.

### Phone
- **Changes (`#337`):** All files stand open, one under the other, with line numbers and code colours.
- **Stays current (`#336`):** An open phone app says "Update ready" after each new build, and keeps what was half written.
- **Tailscale on macOS (`#327`):** weft sees a running Tailscale also when it was opened from Finder or the Dock.

### Security
- **Phone connection (`#334`):** The server answers only to this computer's own names and refuses Tailscale Funnel. A phone opens only projects that weft knows and folders it can find by browsing, never keys, sign-in files or git's own files. "Redact secrets" knows many more forms.
- **Your project (`#330`):** `.env` files and keys stay out of restore points unless you turn `.env` files on. weft asks again when a start or install script changed. Pictures from the web in an agent's text do not load by themselves.
- **Misclicks (`#330`):** A button that has just changed or appeared does not take a click at once, for Stop and Send and for permission questions.

### Fixed
- What you type while an agent uses a page keeps its order (`#337`).
- An agent no longer gets stuck on every page when the browser does not answer (`#337`).
- An app's pages could stay empty after it started again on another port (`#331`).

### Install
- **Help → Install 'weft' Command…** lets you run `weft .` in a project folder, and each release has a Homebrew cask (`#330`).

### Removed
- The ghost overlay (Compare does this) and the second usage number on the phone (`#335`).

## v0.6.1 — December 2026

### Remote PWA Reliability, Blank Threads & Send All
- **Blank new threads (`#325`):** Select an agent and tap `Start thread` without typing first, so you can pick model, effort, access, or attach files before your first message.
- **`Send all` & full queue parity (`#325`):** Added `Send all` on stacked queues (`waiting: 0, send: true`), hid Remove on already-delivered (`given`) messages, gated actions on `starting`/`signin`/`stopping`, cross-locked busy states, and mirrored desktop `kept` status copy and labels (`Send` vs `Send now`).
- **Eliminated ghost queues & stale merges (`#325`):** Removed `omitempty` on mutable `ThreadSummary` fields (`Queue`, `Focus`, `Problem`, `Pending`, `PendingGates`, `ChildCount`, `ChildAsking`, `ChildWorking`, `Access`, `Commands`, `Options`, `Stopping`), switched `App.svelte` to wholesale row replacement, added monotonic request-sequence guards, populated child counts across partial endpoints, and auto-refreshed on `409 Conflict`.
- **Idempotency & race safety (`#325`):** Added SHA-256 request fingerprinting + singleflight reservation against duplicate/conflicting retries, isolated per-thread draft/upload/queue mutations across switches (Remote + desktop `AgentPanel`), allowed files-only messages with clean orphan cleanup, and restored `400` on empty `/thread/send`.
- **Folder browser resilience (`#324`):** Prevented folder browser timeouts on large/slow directories and added abort, retry, and home-folder fallback controls.

### Android, iOS & Desktop Polish
- **Android & iOS PWA (`#325`):** Added `popstate`/`pushState` Back gesture unwinding, `interactive-widget=resizes-content` + `ResizeObserver`-measured popover caps for soft keyboards, `accept="image/*"` camera input + empty-MIME fallback, client-side HEIC/HEIF/AVIF JPEG conversion, touch-guarded `@media (hover: hover)` rules (`30/30`), SW update banner (`v16`), Lightbox broken-image fallback, incoming gate auto-scroll + `Needs your answer ↓` jump pill, landscape safe-areas, `manifest.webmanifest` `"id": "/"`, and fast `Range: bytes=0-0` PDF probes.
- **Desktop (`#325`):** Added a discoverable `Remote` QR button in the footer bar, fixed `Clear older` audit gating (`hasOlderAudit`), gave the `tailscale serve` command full width, kept `RemoteQuickSheet` actions on one clean row, enabled files-only sends in `Composer`, and polished `Full access` shield warning styling.

## v0.6.0 — December 2026

### Remote PWA (Tailscale + isolated loopback server)
- Added weft Remote PWA served over an isolated `127.0.0.1:4747` server for private Tailscale access — zero open ports, zero cloud accounts.
- Added `Settings › Remote` with QR scan-to-pair, one-time pairing codes, per-device access scopes (`Read-only`, `Approve`, `Full prompt`), instant revoke, flat Access menus, and a collapsible Activity log.
- Brought desktop ↔ mobile twin parity to the Remote agent pane: two-row composer, Model/Effort and Guard/Access popovers, Usage badge with `/usage` fallback, live `/` and `@` autocomplete, `//usage` typo hint, neutral Stop button, `Queue` / `Interrupt & send` with stacked dashed queue pile, rich Markdown replies, inline colored diffs, and single-file `DiffView`.
- Added safe project & external file access: home-scoped folder browser, inline image thumbnails and pinch-zoom Lightbox (including thread-referenced images), `.md` reader, `.pdf` viewer, `.docx` attachment downloads, and streaming downloads up to `100 MiB` for non-risky files, with secret redaction on by default.
- Resolved raw agent IDs to friendly display names across the Remote PWA header, usage sheet, parent bar, question heading, subagents, and drawer search (`#322`).

### Agent Harness & Verification
- Upgraded `weft_state` to v2, added `app_output` cursor/grep/safe truncation, fast-fail `app_run`, and terminal close (`#303`).
- Normalized page diffs, added `page_read` modes (compact/full), fixed inner scroll & `page_run` errors (`#299`), and fixed `page_log` / `page_do` stale-element reporting (`#321`).
- Added `java -jar` static sync, byte-level static asset comparison, unchanged-read skipping, and agent-write hooks (`#301`, `#313`).
- Hardened MCP contracts, `tools.go` validation, guardrail safety, thread title isolation, compact briefing, and sign-in URLs (`#297`, `#298`).
- Prevented mid-turn `reloadAll()` iframe teardown and stabilized CI test races (`#316`).

### Desktop Editor, Trash & Design Language
- Added VS Code parity in the desktop explorer/editor: multi-select, drag-and-drop, right-click tab menus, and editor status strip (`#317`).
- Added dedicated left-rail `TrashView` with refcount-safe `Book.Forget` / `Book.EmptyTrash`, safer `Cancel`-first / `--madder` permanent-delete confirmation, and renamed `Team` → `Subagents` (`#318`, `#321`).
- Replaced the agent icon with the S2 weave-knot + diagonal sparkle trio (`#319`).
- Completed deep backend, UI, shell, and Over-and-under design-language audit fixes (`#314`, `#315`).
