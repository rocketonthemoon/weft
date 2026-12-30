# Changelog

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
