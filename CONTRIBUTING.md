# Contributing

You need Go, Node.js 22.18 or newer, and git.

```sh
npm ci && npm --prefix shell ci
npm start                               # builds everything and opens weft
```

## Before you open a pull request

```sh
npm run lint && npm run typecheck && npm test
go vet ./cmd/... ./internal/...
go test -race ./cmd/... ./internal/...  # not ./...: node_modules holds Go files too
npm run build && npm --prefix shell run build:core && npm --prefix shell test
```

The last line opens real windows. On a Linux server put `xvfb-run -a` before `npm --prefix shell test`. CI runs all of this on Linux, macOS and
Windows, makes the installers and scans the finished program.

## How the parts talk

- The window (`shell/`) starts `weft-core` and shows the interface that it serves on `localhost`. Every request carries a secret that is new at
  each start.
- Each page on the canvas is a frame with your app in it. It never gets the secret, and never sees weft's page. A small helper
  (`shell/src/preload.cjs`) reports clicks and places; treat everything it says as text from a stranger.
- weft's own state goes into SQLite (`internal/store`), never into the project.
- No agent is built in, preferred or named in the interface.

## Style

- Go: errors are sentences for people ("The project was not found."). No global state.
- TypeScript: only what can be stripped (no `enum`, `namespace` or parameter properties), `import type` for types, `.ts` in imports.
- Every fault that is fixed gets a test that fails without the fix. Tests wait for what they need to see, not for a time.
