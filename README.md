# <img src="assets/logo.svg" width="28" alt=""> weft

Design on your running app. Open your project, and every page of it stands live on one canvas. Use it, change it, or
mark a part of it and ask your agent. What changes is your code.

![weft with a ferry site open: its three pages live on the canvas, a heading chosen, its layers on the left and its design on the right, the terminal below](assets/images/weft-canvas.png)

> weft 0.5 is new and young: keep your work in git. It is a desktop app for macOS, Windows and Linux.

## What it does

- **Your app is the design file.** The pages are the real ones, with their scripts, sign-in and data. Click a link and you move to the page
  it leads to.
- **Draw what does not exist yet.** A design is a canvas of artboards to draw on freely: frames, shapes, text and pictures. It is saved as one file
  in your project, `name.weft`, plain HTML and CSS that git and your agent can read. The agent can change it, or build it in the app.
- **Any project.** weft reads the project and proposes how to run it; you approve or change the commands. If your app is already running, type
  its address. A folder with only files needs no command.
- **Change a style, get a change in code.** Choose an element, move a slider, and weft writes it where the style is written. When one line of
  code makes several elements, you decide: all, or only this one. Where weft isn't sure of the place, it leaves the change to the agent.
- **Your agent, your choice.** Add any agent that speaks the [Agent Client Protocol](https://agentclientprotocol.com). Drag over a part of a
  page and it gets the picture, the page and the element. You see every change, keep it or reject it, and can undo a whole turn.
- **An agent that sees its work.** It can use your running app on the canvas, read its errors, take pictures, restart it, commit, search the web, or give
  work to another agent. You see each step, a click of yours takes over, and weft asks before what is risky.
- **An editor underneath.** Files, code tabs, search and replace over files and pages, images, and terminals for what your project runs and for yourself.
- **Room where you want it.** Drag the edge of a pane, or shut it: left `Ctrl+B`, terminal `Ctrl+J` (a new one: <kbd>Ctrl+Shift+`</kbd>), right `Ctrl+Alt+B`.
- **Git.** Branches, line by line changes, commits, conflicts, push and pull requests, on the branch you choose.
- **Comments** stay at their element when the page changes.
- **Export.** Pages, artboards or one element as PNG or PDF, and pages as video.

## Get it

The installers are at the [releases](https://github.com/rocketonthemoon/weft/releases/latest): `.dmg` for macOS (`arm64` for Apple's own
processors, `x64` for Intel), `.exe` for Windows, `.deb` for Debian and Ubuntu. They are not signed yet, so macOS and Windows warn when you open them.

**Coming from 0.4?** 0.5 is a new program. It does not open the projects of 0.4, and leaves their files where they are. On Windows, uninstall 0.4
first; otherwise both stay installed.

Or run it from the code, with [Go](https://go.dev/dl/) and Node.js 22.18 or newer:

```sh
npm ci && npm --prefix shell ci
npm start
```

## Your files and your safety

- weft works directly in your project folder, on the branch that is checked out. It adds no files of its own.
- What weft itself remembers stays on your computer, in `weft` in your system's folder for settings: `weft.db` with a copy for each of the last
  5 days, earlier versions of your files, and what you did not save. `settings.json` there holds your own settings, the same as in the Settings tab.
- **A file is always whole**, also after a crash, a power cut or on a full disk: weft writes the new version beside the old one and then swaps them.
- **Earlier versions stay.** Everything that you or an agent change through weft can come back from the file's History. It keeps the last
  50 versions of each file, or as many as you choose in Settings.
- **Closing loses nothing.** Text that you did not save is there the next time, still not saved.
- Copies of `.env` files are among the earlier versions. Only your user can read them, but so can the programs that you run.
- It is no backup: the history is on the same disk. Push your work, too. All cases, their tests and the limits:
  [What can go wrong](docs/live-app-canvas/failures.md).
- weft asks before it runs commands it hasn't run before, and again when they change.
- The app on the canvas has no access to weft or to your files. How: [`shell/src/guard.mjs`](shell/src/guard.mjs).
- An agent is a program that runs with your rights, like any other. weft shows what it asks for, but can't hold it back from
  everything. Add only agents you trust. What it may do in weft without a question is your choice in each thread; what a page says could
  mislead it, so give full access only where you trust the app, too.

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
