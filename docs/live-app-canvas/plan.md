# Live app canvas: plan

Status: built. What is still open is at the end of the implementation plan. How to build it: [implementation.md](implementation.md). How it looks: [language.weft](design/language.weft). It was built on the
branch `experiment/live-app-canvas` and is in `main` since then.

## The idea

Open a project folder. Ask the agent to run it. Every page of the running app shows as a live artboard
on the canvas. Use it, edit it, or drag over a part of it and ask for a change. The files in the project
change, and git keeps track. For a
screen that does not exist yet there are designs: artboards to draw on freely, each design one file of the project.

## Decisions already made

- weft works on the project's own files. The agent talks to weft over ACP.
- **Agents can control weft**: the app's pages, running and terminals, weft's window and git, and other agents. weft gives
  each thread its own tools over a small MCP server that is built in, so there is nothing to set up. (This replaces an
  earlier decision, "No MCP".) New threads ask before what is risky; the person can choose another way for each thread.
- A four-mode toolbar (`ToolBar`) sits at the bottom of the canvas: **Use the app** (`V`), **Choose an element** (`S`), **Move the canvas** (`H`), and **Comment** (`C`, click an element or drag over an area to ask your agent about it).
- The terminal opens at the bottom, chat is on the right.
- **Designs are files too.** A design ends in `.weft` and is plain HTML and CSS, so git, the editor and every agent can work with it.
- The Vector Store and the Design System are gone.
- The look is weft's own, "Over and under" (`design/language.weft`), chosen in December 2026 over the earlier
  VS Code look. What is chosen lies over and joins what it opens. Three fine lines are the seam between two panes.
  A light thread leads from a page or file in the list to where it is shown, a pink one from the agent to the page it
  changes. The layer icons use weft's own SVG set (in `ui/src/live/icons.css`). What can be used shows it before the pointer is there: a list to choose from and a
  button that does something have a frame, what goes somewhere is underlined. The model, the effort and the permission
  at the message box have the frame too, though the drawing shows them as plain text.
- What you choose after `@` stays in the sentence, as `@path`, and goes along as long as it stands there. A command
  (`/review @app.ts`) reaches the agent as one text: Codex knows it only by the first part of a message, Claude by the last.
- The agent panel works like Zed's: threads, editable requests, approval in place, keep or reject per change.
- **weft is a desktop app** and nothing else.
- **State in SQLite.** weft's own state is one database file on the person's computer. Nothing is added to the project.
- **Export stays.** PNG, PDF and video, now taken from the real running pages: one element, one page
  or all pages.
- **No backward compatibility.** Projects made with the current weft do not have to open in the new one.
- **Any agent.** No agent is built in, preferred, or named in the interface. People add agents that speak ACP, from the public ACP
  registry or with their own command, and configure each one. Every thread picks its agent.
- **The real codebase.** weft works directly in the opened folder, on the branch that is checked out. It makes no
  copy and never creates or switches a branch by itself. The person picks the branch.
- The canvas is an editor tab. Code files and diffs open as editor tabs next to it.
- The left side has six views: Pages, Files, Search, Images, Run, Source Control. The gear below them opens Settings as a tab beside the canvas.

## Two rules that shape everything

**1. Every project runs differently.** weft never assumes a command.

1. The agent reads the project: README, Makefile, package.json, docker-compose.yml, Procfile, manage.py,
   go.mod and similar.
2. It proposes a run plan: one or more commands, what each is for, and the file it came from.
3. The person can edit it, then approves. weft saves it for this project on this computer.
4. weft runs the commands in its terminal, reads the address from their output, and checks that it answers.
5. If a command fails, weft shows the real error and offers to let the agent fix it or to edit the command.

**2. The running app is not the codebase.** What is on screen is a result; what gets edited is the source.

| On screen | In the code | What weft does |
| --- | --- | --- |
| One of three rows | One component used three times | Asks: all of them, or only this one |
| Text from a database | No file holds it | Says so, and does not pretend to edit it |
| A styled element | A class, a stylesheet or a theme | Finds the source, shows file and line |
| Not sure where it comes from | Several candidates | Says it is not sure and lets the agent look |

A visual edit has four visible states: **On the page only**, **Saving to (file)**, **Saved in code**, and **Likely**
(probably here — weft leaves changes to the agent when it is not sure of the exact source line).
After saving, the page reloads by itself, or the process that needs it is restarted.

## How it works

The desktop app moves from Wails to Electron. Wails uses the browser engine of each system (WebKit on Mac
and Linux), so the same project could look and behave differently per computer. Electron brings its own
Chromium, so the project runs in the same browser everywhere, inside weft.

```
Electron window (Chromium)           weft core (Go)                   your project
+--------------------------+         +------------------------+       +------------------+
| canvas                   | <-----> | terminals              | ----> | your commands    |
|   live pages in frames ----------------------------------------->   | running app      |
| chat, design, terminal   | <-----> | agent link (ACP)       | <---> | agent            |
| Electron main process    |         | files, git, undo       | <---> | project files    |
+--------------------------+         +------------------------+       +------------------+
```

- **Pages load straight from the app's own address.** No go-between that rewrites pages, so sign-in and live
  reload have the best chance to work as in a normal browser.
- **Each page is an ordinary frame on the canvas,** because frames zoom and move with it. Electron's docs
  advise against its `webview` tag, and its other option (`WebContentsView`) sits outside the page, which
  does not suit a canvas.
- **A small helper runs inside each page.** Electron can place it there, which an ordinary browser would not
  allow. It reports what is under the pointer, applies a temporary style and reports link clicks. Project
  files are not changed for this.
- **Nothing in the running app is switched off.** JavaScript, forms, network calls, storage, WebSockets, live
  reload, pop-ups, downloads and file pickers work as in a normal browser. weft adds no sandbox that turns
  these off. Camera, location and similar still ask first, as in any browser.
- **Some sign-in providers refuse to load in a frame** (Google, for example). weft opens those in a normal
  window that shares the same session, then returns to the page on the canvas.
- **Pages that refuse to be shown in a frame** (a security header) are allowed only for the approved local
  address of the open project, never for other sites.
- **The running app is kept apart from weft.** Its pages get no Node.js and no access to weft's files,
  terminal or agent. Messages from the helper are checked for sender and shape.
- **The Go code stays.** It runs as a separate process that Electron starts and stops. We replace the desktop
  shell (`desktop/`, about 2,900 lines of Go plus `nativerender`), not the core.
- **Desktop app only.** Only the desktop app controls Chromium, so the browser and Docker versions end when
  the new weft is finished.
- **Pages.** Found from the project where the framework makes it possible (file routes, `rails routes`,
  Django URLs), otherwise by following links from the first page. A page such as `/trips/[id]` needs a
  real example; weft takes it from a link, or asks.
- **Artboards.** Only pages in view are live. The others show their last picture until they come into
  view, so a project with 60 pages does not open 60 browsers.
- **Agent.** Started by weft over ACP. A dragged area goes with the message as a picture, together with
  the page, the element and its likely source file.
- **Undo.** weft takes a snapshot before each agent turn, so one click restores the files. It never
  resets work the person had before.
- **Git.** The person's own git, so their settings, hooks and sign-in keep working.

## What we keep, add and remove

| Keep and adapt | Add | Remove at the end |
| --- | --- | --- |
| Canvas pan, zoom and selection (`ui/src/editor`) | Electron shell and page helper | Vector Store (`internal/illustrations`) |
| Tabs, command menu, comments | Terminals | Design System (`internal/designsystem`, `designdocs`, `designtokens`) |
| Snapshots (`internal/checkpoint`) | Agent link over ACP | MCP server (`internal/mcp`, `cmd/weft-stdio`) |
| Go core, started by Electron | Page finder, source finder | Wails shell (`desktop/`), the old design files (designs are plain HTML now) |
| Desktop settings, menus and installers, redone for Electron | Project files, search, git panes | |

The remove column is a list to confirm, not a decision.

## Steps

Each step ends with something to try. We stop and look before starting the next one.

**1. Prove it.** A small Electron window with the Go core behind it. Open a folder, run plan, terminal, pages live on the canvas, links move between artboards.
- Tried on three different projects: Next.js with a Go API, Django, and a plain static site.
- Close the current gap where any app on localhost is trusted (`OriginAllowed`, `internal/app/app.go`)
  and where a GET from another site can start an export (`internal/httpapi/csrf.go`).
- A test page checks forms, pop-ups, storage, cookies, WebSockets, downloads and file pickers on the canvas
  and compares the result with the same page in its own window.
- Done when: all three open from the prompt with no hand-written settings, a link moves the canvas, live
  reload works, signing in works, the canvas stays smooth with ten pages, it runs on Mac, Windows and Linux,
  and a test shows a page in the app cannot reach weft.
- Stop and rethink if: common apps break inside a frame in a way we cannot fix.

**2. Ask.** Chat over ACP, drag to send a picture, approve commands and edits, undo a turn.
- Done when: "Show the platform next to the time" on a dragged row changes the right files in all three
  projects, and undo puts every file back.

**3. Edit.** Element tags, the Design panel, source finder, the three saving states, Files and Code.
- Done when: size, corners, gap and colour can be changed on the page and end up in the right file, and
  weft says so when it is not sure.

**4. Ship.** Branch, changes in plain words, commit, pull request, history.
- Done when: a change goes from drag to open pull request without leaving weft.

**5. The rest of the left side.** Search, Images, Settings.

**6. Clean up.** Remove what is no longer used, rewrite the README, decide on merging to `main`.

## Risks

| Risk | What we do about it |
| --- | --- |
| Finding the exact source differs per framework | Exact match where the framework gives it, agent search elsewhere, and always show how sure we are |
| Sign-in cookies can be blocked inside a frame | Test in step 1. weft's window and the app both on `localhost` should avoid it; the fallback is one page in its own view |
| Electron makes the app larger and needs regular security updates | Accept the size, automate the updates, and follow Electron's security checklist from the start |
| Clicking in a live app changes real data | Show which address and services the app uses, and warn when it does not look local |
| Commands from an unknown project can harm the computer | Nothing runs before approval, the exact command is shown, approvals are per project |
| Many live pages use a lot of memory | Only pages in view are live |
| Terminals work differently on Windows | Try one early in step 1, not at the end |
| Dragging conflicts with sliders or maps in the app | Dragging that starts on such a control belongs to the app; hold a key to ask there |
