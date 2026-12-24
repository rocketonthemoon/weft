# <img src="assets/logo.svg" width="28" alt=""> weft

Design on your running app. Open your project, and every page of it stands live on one canvas. Use it, change it, or
mark a part of it and ask your agent. What changes is your code.

![weft with a ferry site open: its three pages live on the canvas, a heading chosen, its layers on the left and its design on the right, the terminal below](assets/images/weft-canvas.png)

> weft is an early test version (0.5 alpha). It is a desktop app for macOS, Windows and Linux.

## What it does

- **Your app is the design file.** The pages are the real ones, with their scripts, sign-in and data. Click a link and you move to the page
  it leads to.
- **Any project.** weft reads the project and proposes how to run it; you approve or change the commands. If your app is already running, type
  its address. A folder with only files needs no command.
- **Change a style, get a change in code.** Choose an element, move a slider, and weft writes it where the style is written. When one line of
  code makes several elements, you decide: all, or only this one. Where weft isn't sure of the place, it leaves the change to the agent.
- **Your agent, your choice.** Add any agent that speaks the [Agent Client Protocol](https://agentclientprotocol.com). Drag over a part of a
  page and it gets the picture, the page and the element. You see every change, keep it or reject it, and can undo a whole turn.
- **An editor underneath.** Files, code tabs, search and replace over files and pages, images, and terminals for what your project runs and for yourself.
- **Room where you want it.** Drag the edge of a pane, or shut it: left `Ctrl+B`, terminal `Ctrl+J` (a new one: <kbd>Ctrl+Shift+`</kbd>), right `Ctrl+Alt+B`.
- **Git.** Branches, line by line changes, commits, conflicts, push and pull requests, on the branch you choose.
- **Comments** stay at their element when the page changes.
- **Export.** Pages or one element as PNG, PDF or video.

## Get it

There is no release yet. The installers of each version are kept for 14 days at the
[CI runs](https://github.com/rocketonthemoon/weft/actions/workflows/ci.yml) (open a run, then "Artifacts"). They are not signed yet, so macOS
and Windows warn when you open them.

Or run it from the code, with [Go](https://go.dev/dl/) and Node.js 22.18 or newer:

```sh
npm ci && npm --prefix shell ci
npm start
```

## Your files and your safety

- weft works directly in your project folder, on the branch that is checked out. It adds no files of its own.
- What weft itself remembers is in one SQLite file on your computer: `weft.db`, in `weft` in your system's folder for settings.
- weft asks before it runs commands it hasn't run before, and again when they change.
- The app on the canvas has no access to weft or to your files. How: [`shell/src/guard.mjs`](shell/src/guard.mjs).
- An agent is a program that runs with your rights, like any other. weft shows what it asks for, but can't hold it back from
  everything. Add only agents you trust.

## How it is built

| Folder | What is in it |
| --- | --- |
| [`shell/`](shell/) | the desktop window (Electron), and the installers |
| [`ui/`](ui/) | the interface (Svelte 5) |
| [`cmd/weft-core/`](cmd/weft-core/) | the Go program behind the window. It works with files, commands, git and agents |
| [`internal/`](internal/) | its parts: `live` (what the interface asks for), `agent`, `gitcli`, `source` (finds the code of an element), `runplan` (how to run a project), `term`, `restore` (undo), `store` (SQLite), `pdfutil`, `videoutil` |
| [`docs/live-app-canvas/`](docs/live-app-canvas/) | the plan and the design |

[CONTRIBUTING.md](CONTRIBUTING.md) says how to work on it.

## Licence

[Apache 2.0](LICENSE). The licences of the software and icons that weft contains come with every installer, in the folder `resources`.
The icons are [Codicons](https://github.com/microsoft/vscode-codicons) (CC BY 4.0).
