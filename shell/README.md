# weft's desktop window

Electron shows the interface; `cmd/weft-core`, a Go program, works with files and processes. Try it from the repository:

```sh
npm ci && npm run build        # the interface, into public/
cd shell && npm ci && npm start
```

Start your own app first (or one of `test/fixtures/apps`) and type its address.

`npm test` checks the window with a real app in it. On a Linux server: `xvfb-run -a npm test`.

| File | What it does |
| --- | --- |
| `src/main.mjs` | the window, and what the frames of the canvas report |
| `src/core.mjs` | starts and stops the Go program |
| `src/guard.mjs` | what the app in the canvas may do, and what it may not |
| `src/preload.cjs` | the small helper in each page, out of the page's reach |
