# <img src="assets/logo.svg" width="28" alt=""> weft

The agent design harness. Your agents design right on your running app: weft shows them its pages, checks their work and
leaves the last word to you. What changes is your code.

It is not a design tool. A design tool draws a picture of an app that somebody has to build again. weft is what stands around
the agent that you already have: it sees your app live on one canvas, you point at what you mean, and "done" is checked.

[![weft with a music app on its canvas: an agent has added a shuffle button, and three files wait for review](assets/media/point.jpg)](assets/media/point.mp4)

[Website](https://weftdesign.vercel.app/) | [On your phone](https://weftdesign.vercel.app/remote.html) | [Design language](https://weftdesign.vercel.app/design.html) | [Changelog](CHANGELOG.md) | [Contributing](CONTRIBUTING.md)

> weft 0.6 is new and young: keep your work in git. It is a desktop app for macOS, Windows and Linux
> ([get 0.6.3](#get-it)). Click a picture to see its film.

## What it does

**For your agents**

- **Your agent, your choice.** Add any agent that speaks the [Agent Client Protocol](https://agentclientprotocol.com), such as Google Antigravity,
  Claude or Codex, and sign in with the plan you have. Several can work side by side, each in a thread of its own.
- **Model, effort & access in the prompt box.** Start a blank thread without typing first, pick a model and effort level, check the circle that says how full its memory is
  (or run `/usage`), and toggle **Ask always**, **Ask for risky**, or **Full access**.
- **It sees its work.** It can use your running app on the canvas, read its console errors, take pictures, restart it, commit, search the web, or
  delegate work to subagents. You see each step, and a click of yours takes over. An answer from the web names its sources.
- **Nothing runs unseen.** Each step opens: what it ran, what came out, and the picture it looked at. Subagents and commands in the background stand in a list above the message box. Open one to follow it live. A subagent can be stopped by itself.
- **Point at what you mean.** Drag over a part of a page, and it gets the picture, the page, the element and its line in the code.
  Write a note on each mark, or sketch on it.
- **See the idea first.** An agent can draw a mockup on the canvas, one artboard for each idea, before it changes code. **Build this** sends the one you
  like back to it.
- **What it hands you, opens here.** Pictures and films have weft's own viewer, beside the thread.
- **Threads in one list.** They stand beside the agent, with a search, and show which one works and which one asks you.
- **Messages wait their turn.** What you write while an agent works is queued. Hold one (or open its three dots) to send it immediately, edit,
  copy or drop it, or hit **Send all**.
- **"Done" is checked.** After a change weft runs your project's own checks, and what broke goes back to the agent. weft finds them for JavaScript, Go
  and Django; for any other project your agent looks for them. None runs before you say so.
- **Goals and set times.** `/goal` lets it go on until something is reached and the checks pass. `/schedule` starts a task at a set time while weft
  is open with your project.
- **You keep the last word.** Keep or reject every change line by line (even while the agent works), restore deleted files from **Trash**, or undo
  a whole turn.

**From your phone (Remote PWA over Tailscale)**

- **Private by default.** Turn on **Settings › Remote** (or click **Remote** in the footer bar). weft runs a separate loopback server
  (`127.0.0.1:4747`) reachable only over your private Tailscale network — no public ports, no cloud account.
- **QR pairing & scoped access.** Scan a one-time 8-character QR code, approve the phone on your computer, and pick **Read-only**, **Approve**, or
  **Full prompt** per device. Revoke or Lock all devices anytime.
- **Same pane on mobile.** Two-row composer, model & effort picker, Guard shield, the circle for the memory and `/usage`, `/`, `@`, every changed file open line by line,
  project file previews (`.md`, `.pdf`, images, downloads up to 100 MiB with secret redaction), window screenshots, camera/HEIC upload, Android Back
  gestures, and stacked queues with **Send all**.
- **You see what you allow.** A question shows the whole command, where it runs, and every changed line. What the phone can't show, such as a part that may
  hold a secret, you can only allow on your computer.
- **Any screen.** On a tablet or in a computer's browser it uses the whole width, with your threads at the left and changes beside the thread.
- Full setup guide: [weftdesign.vercel.app/remote.html](https://weftdesign.vercel.app/remote.html).

**For you**

- **Your app is the design file.** The pages are the real ones, with their scripts, sign-in and data. Click a link and you move to the page
  it leads to.
- **Change a style, get a change in code.** Choose an element, move a slider, and weft writes it where the style is written. When one line of
  code makes several elements, you decide: all, or only this one. Where weft isn't sure of the place, it leaves the change to the agent.
- **Draw what does not exist yet.** A design is a canvas of artboards to draw on freely: frames, shapes, text and pictures. It is saved as one file
  in your project, `name.weft`, plain HTML and CSS that git and every agent can read. The agent can change it, or build it in the app.
- **Any project.** weft reads the project and proposes how to run it; you approve or change the commands. If your app is already running, type
  its address. A folder with only files needs no command.
- **A familiar editor underneath.** Multi-select files, drag-and-drop, tab menus, code tabs beside the canvas, search and replace over files and
  pages, **Trash** with Cancel-first delete confirmation, and terminals for what your project runs and for yourself.
- **Room where you want it.** Drag the edge of a pane, or shut it: left `Ctrl+B`, terminal `Ctrl+J` (a new one: `` Ctrl+Shift+` ``), right `Ctrl+Alt+B`.
- **Git.** Branches, line by line changes, commits, conflicts, push and pull requests, on the branch you choose.
- **Comment** on a page: click elements or drag over areas, and ask your agent about all of them in one message.
- **Export.** Pages, artboards or one element as PNG or PDF, and pages as video.

## Films

The real weft with a real agent. Waiting is cut or sped up, and nothing else is changed.

| | |
| --- | --- |
| [![An agent adds a shuffle button to a music app](assets/media/point.jpg)](assets/media/point.mp4)<br>Point, watch, decide | [![Two ideas for a page, drawn next to each other](assets/media/idea.jpg)](assets/media/idea.mp4)<br>See the idea first |
| [![weft on a computer, and the same thread on a phone](assets/media/phone.jpg)](assets/media/phone.mp4)<br>Leave your desk | [![A phone is paired with weft on a computer](assets/media/connect.jpg)](assets/media/connect.mp4)<br>Connect your phone. Tailscale is a stand-in here |

[The changes on a phone, line by line](assets/media/changes.mp4)

## Get it

Download [weft 0.6.3](https://github.com/rocketonthemoon/weft/releases/tag/v0.6.3) (or the [latest release](https://github.com/rocketonthemoon/weft/releases/latest)):

- macOS: [arm64 `.dmg`](https://github.com/rocketonthemoon/weft/releases/download/v0.6.3/weft_0.6.3_mac_arm64.dmg) (Apple's own processors) or [x64 `.dmg`](https://github.com/rocketonthemoon/weft/releases/download/v0.6.3/weft_0.6.3_mac_x64.dmg) (Intel)
- Windows: [x64 `.exe`](https://github.com/rocketonthemoon/weft/releases/download/v0.6.3/weft_0.6.3_win_x64.exe)
- Debian and Ubuntu: [amd64 `.deb`](https://github.com/rocketonthemoon/weft/releases/download/v0.6.3/weft_0.6.3_linux_amd64.deb)
- Checksums: [`SHA256SUMS`](https://github.com/rocketonthemoon/weft/releases/download/v0.6.3/SHA256SUMS)

The installers are not signed yet, so macOS and Windows will warn when you open them.

From the desktop app, choose **Help → Install 'weft' Command…** to install the `weft` CLI so you can run `weft .` in any project folder.

Each release also attaches a dual-arch Homebrew cask (`weft.rb`, generated with `scripts/gen-cask.mjs` from `SHA256SUMS`), and Linux users can verify and install via `scripts/install.sh`:

```sh
# Linux (verifies SHA256SUMS; installs AppImage to ~/.local/bin when published, or downloads the .deb with --deb)
./scripts/install.sh --deb
```

Or run weft from the code, with git, [Go](https://go.dev/dl/) and Node.js 22.18 or newer:

```sh
git clone https://github.com/rocketonthemoon/weft.git
cd weft
npm ci && npm --prefix shell ci
npm start
```

**Coming from 0.4?** 0.5 is a new program. It does not open the projects of 0.4, and leaves their files where they are. On Windows, uninstall 0.4
first; otherwise both stay installed.

## Your files and your safety

- weft works directly in your project folder, on the branch that is checked out. It adds no files of its own.
- What weft itself remembers stays on your computer, in `weft` in your system's folder for settings: `weft.db` with a copy for each of the last
  5 days, earlier versions of your files, and what you did not save. `settings.json` there holds your own settings, the same as in the Settings tab.
- **A file is always whole**, also after a crash, a power cut or on a full disk: weft writes the new version beside the old one and then swaps them.
- **Earlier versions stay.** Everything that you or an agent change through weft can come back from the file's History. It keeps the last
  50 versions of each file, or as many as you choose in Settings.
- **Closing loses nothing.** Text that you did not save is there the next time, still not saved.
- `.env` files, credential folders (such as `.ssh`, `.aws`, `.kube`, `.docker` and `.config/gcloud`), and private keys are left out of undo
  history by default. You can opt `.env` files back in under Settings ("Include .env files in undo history"), where only your user can read
  them, as can the programs that you run.
- It is no backup: the history is on the same disk. Push your work, too. All cases, their tests and the limits:
  [What can go wrong](docs/live-app-canvas/failures.md).
- weft asks before it runs commands it hasn't run before, and again when they change.
- The app on the canvas has no access to weft or to your files. How: [`shell/src/guard.mjs`](shell/src/guard.mjs).
- An agent is a program that runs with your rights, like any other. "Ask always" puts it into its own mode that asks, if it has one, as
  Claude and Codex do. weft can't hold it back from everything, so add only agents you trust. What it may do in weft without a question is
  your choice in each thread; what a page says could mislead it, so give full access only where you trust the app, too.

## How it is built

| Folder | What is in it |
| --- | --- |
| [`shell/`](shell/) | the desktop window (Electron), and the installers |
| [`ui/`](ui/) | the interface (Svelte 5) and Remote PWA (`ui/src/remote/`) |
| [`cmd/weft-core/`](cmd/weft-core/) | the Go program behind the window. It works with files, commands, git, remote and agents |
| [`internal/`](internal/) | its parts: `live` (what the interface asks for), `remote` (Tailscale Remote PWA server & pairing), `agent`, `gitcli`, `source` (finds the code of an element), `runplan` (how to run a project), `term`, `restore` (undo), `history` (earlier versions), `safe` (writes whole files), `disk` (room that is left), `store` (SQLite), `tools` (what an agent can use in weft), `pdfutil`, `videoutil` |
| [`docs/live-app-canvas/`](docs/live-app-canvas/) | [how it works](docs/live-app-canvas/how-it-works.md), the look, and [what can go wrong](docs/live-app-canvas/failures.md) |

[CONTRIBUTING.md](CONTRIBUTING.md) says how to work on it.

weft's look is a design language of its own, "Over and under": what you choose lies over three fine lines, and a thread leads from a name to the thing
it names. White is yours, pink is the agent's. [Read about it](https://weftdesign.vercel.app/design.html), or open this folder in weft and
choose [`language.weft`](docs/live-app-canvas/design/language.weft) under Designs.

## Licence

[Apache 2.0](LICENSE). The licences of the software and icons that weft contains come with every installer, in the folder `resources`.
weft's icons are its own; the code editor brings [Codicons](https://github.com/microsoft/vscode-codicons) (CC BY 4.0). The fonts are [Inter](https://github.com/rsms/inter) and
[JetBrains Mono](https://github.com/JetBrains/JetBrainsMono) (both SIL Open Font License 1.1).
