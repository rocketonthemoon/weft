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
| `src/update.mjs` | says when there is a newer weft |
| `src/preload.cjs` | the small helper in each page, out of the page's reach |

## Installers

`npm run dist` makes the installer for the system it runs on, in `dist/`: `.dmg` for macOS (one for each kind of processor), a setup program for
Windows, `.deb` for Linux. `node test/packaged.mjs <program>` checks a finished program. CI does both, and keeps the installers for 14 days.

They are not signed yet, so macOS and Windows warn when somebody opens them. Signing needs keys that only the owner of the project can get:

| For | Get | Give it to `npm run dist` as |
| --- | --- | --- |
| macOS | a "Developer ID Application" certificate (Apple Developer Program) | `CSC_LINK`, `CSC_KEY_PASSWORD` |
| macOS, so that it opens without a warning | an app password for notarization | `APPLE_ID`, `APPLE_APP_SPECIFIC_PASSWORD`, `APPLE_TEAM_ID` |
| Windows | a code signing certificate | `WIN_CSC_LINK`, `WIN_CSC_KEY_PASSWORD` |

Keep them as secrets of the repository with these names, never in a file of it. The release workflow uses the ones that are there.

To release: set `version` in `shell/package.json`, then push the tag `v<version>`. The installers land on a draft release, which you look at and publish.

weft looks for a newer release when it starts and says so in Settings. It does not replace itself: without a signature it could not tell whether an
update is really from this project.
