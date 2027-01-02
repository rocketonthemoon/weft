# How weft works

What each part does, why it is so, and what was measured. What can go wrong is in [failures.md](failures.md).

## The parts

```
shell/            Electron: window, menus, frame rules, page helper, starts and stops the core
cmd/weft-core     the Go core
internal/live     HTTP and WebSocket routes for live projects
internal/runplan  what to run, where it was found, what was approved, and the pages of the app
internal/term     terminals and processes
internal/agent    agent link over ACP
internal/project  files, search, watching for changes
internal/gitcli   the person's own git
internal/source   finds the code behind an element
internal/restore  snapshots for undo
internal/store    weft's own state, in one SQLite file
ui/src/live       the interface (Svelte), in weft's own design language, "Over and under"
```

### Libraries

| For | Choice | Licence | Note |
| --- | --- | --- | --- |
| Shell | `electron`, `electron-builder`, `electron-updater` | MIT | |
| Agent protocol | `github.com/coder/acp-go-sdk` | Apache 2.0 | Version 0.x, so it sits behind our own interface |
| Terminals in Go | `github.com/aymanbagabas/go-pty` | MIT | One library for Mac, Linux and Windows |
| Terminal view | `@xterm/xterm` | MIT | |
| Code and diff view | `monaco-editor` | MIT | VS Code's own editor. Loaded only when a file opens |
| WebSocket | `github.com/coder/websocket` | ISC | |
| State | `modernc.org/sqlite` | BSD 3-Clause | SQLite written in Go, so no C compiler is needed to build for three systems |

## What everything depends on

### How pages load

The interface is served by the Go core at `http://localhost:<port>`. Pages load in ordinary iframes from the
address the app printed.

Why not a custom `weft://` address: the browser would then treat the app as a third party inside weft and hold
back its sign-in cookies. Two `localhost` addresses with different ports count as the same site.

What follows from that:

- Cookies are shared between ports on `localhost`, so weft sets none. It uses a secret per launch.
- weft's own page sends `Origin-Agent-Cluster: ?1`, to ask Chromium to keep it in its own process.
- An app on another name (`127.0.0.1`, `app.test`) counts as another site. weft opens an app that
  prints `127.0.0.1` or `0.0.0.0` as `localhost`; one that answers only to another name is not supported.

### The page helper

It has to run before the app's own code, in every page, without changing the project or being visible to it.

It is a preload script that also runs in frames (`nodeIntegrationInSubFrames`, sandbox on), which Electron marks as experimental.
It is there before the page, stays after reload and navigation, and works with developer tools open.
Framework data (React, Vue, Svelte) sits on the page's own objects, so a second, tiny script reads it in the
page's world and returns plain text only.

Messages from helper to weft:

| Message | Contents |
| --- | --- |
| `hover`, `pick` | element box, tag, short text, class names, path, source hint |
| `navigate` | from address, to address, how (link, script, form) |
| `ready`, `error` | address, title, size, first error |

Messages from weft to helper: `highlight`, `style` (temporary), `clearStyle`, `describe` (elements inside a box).

Every message is treated as untrusted: known type, size limit, plain values, and it must come from a frame of an
approved address. A helper message can never run a command, write a file or approve anything.

### Click, tag, drag

- A **click** goes to the app untouched. A navigation in one artboard is stopped and the canvas moves to the
  artboard of the target page. An unknown page gets a new artboard.
- The **tag** is drawn by weft, above the frame, from the `hover` box.
- A **drag** that starts on normal page content and moves more than 8 px becomes a selection. It belongs to the app
  when it starts on an input, a slider, a canvas, selected text or something draggable. Holding Alt always selects.
- The picture comes from `webContents.capturePage(rect)`: exactly the pixels on screen.

### Keeping the app away from weft

The app is other people's code. It runs next to something that can run commands.

| Danger | Rule | Test |
| --- | --- | --- |
| The app calls weft's API | Exact origin check, plus a secret per launch on every request and socket. No "any localhost" | A fixture page tries every route and gets 403 |
| A GET from another site starts work | Routes that do work are POST | Request test |
| The app reaches Node.js or Electron | No Node.js in any page, isolation and sandbox on, main process checks who sends each message | Fixture looks for `require`, `process`, `ipcRenderer` |
| Loosened frame headers leak out | `X-Frame-Options` and `frame-ancestors` are removed only for frames of the open project's approved address | Another address keeps its headers |
| The app moves the whole window | Top-level navigation is blocked, new windows go through one handler | Fixture tries both |
| A project runs something by itself | Nothing runs before approval. A changed command asks again | Run plan tests |
| Page text gives the agent orders | Page content is sent marked as content, and approvals always show the real command | Fixture page with such text |

### Nothing is switched off

No iframe `sandbox`. Forms, pop-ups, storage, sockets, downloads and file pickers work. Camera, location and
similar ask first. Sign-in pages that refuse frames open in a normal window with the same session.

Fallback when an app does not work in a frame at all: that page opens in a window of its own,
from its tab, with the same sign-in. The design tools do not reach into that window.

An app on `https://localhost` works with a certificate made at home. That is accepted for the app on the canvas only. Its cookies are
marked to hold inside a frame too, because weft itself is `http` and the browser would count the app as another site. Cookies that such an app
sets with JavaScript, without saying `SameSite=None`, still do not hold.

## Data

weft keeps its own state in one SQLite file, `weft.db`, in its settings folder. Nothing is written into the project.

| Table | Contents |
| --- | --- |
| `projects` | folder, name, last opened |
| `run_plans`, `approvals` | the commands of a project, and what the person approved |
| `pages` | pages found, sizes, order on the canvas |
| `agents` | installed agents and their settings, without secrets |
| `threads`, `messages` | conversations with agents |
| `settings`, `layout` | choices, and how the window was left. `comments` holds notes from before weft 0.5: nothing reads them, and nothing deletes them |

Rules: only the Go core opens the file. Each change of the tables is a numbered step that runs once. Secrets stay in the
system's key store. The code and git history stay where they are, in the project. Undo snapshots stay in their private
git folder, because git is made for file versions.

**Run plan**, as it is stored per project:

```json
{
  "project": "/home/me/code/harbor",
  "processes": [
    { "id": "api", "name": "API", "command": "go run ./cmd/api", "cwd": ".",
      "foundIn": "Makefile", "ready": { "port": 8080 } },
    { "id": "web", "name": "Web app", "command": "pnpm dev", "cwd": "web", "after": ["api"],
      "foundIn": "web/package.json", "ready": { "urlFromOutput": true }, "shows": "pages" }
  ],
  "approved": { "by": "person", "commandHash": "sha256:..." }
}
```

**Page**: route, example address, title, where it was found, size, last picture.

**Source hint**: file, line, how sure (`exact`, `likely`, `unknown`), how it was found, number of uses.

**Edit**: element, property, old and new value, scope (`all`, `one`), state (`page`, `saving`, `saved`, `failed`).

One WebSocket at `/live/ws` carries events (process output, page found, file changed, agent update, edit state).
Actions are POST requests under `/live/`.

## Live pages in frames

Measured with Electron 45.8.2 on Linux, 23 December 2026:

| Question | Result |
| --- | --- |
| Sign-in inside a frame (Django, which also refuses frames) | Works when weft and the app both use `localhost`. With weft on `127.0.0.1` it fails (403), because the cookies then belong to another site |
| Apps that print `127.0.0.1` or `0.0.0.0` | weft opens them as `localhost`. An app that answers only to another name is not supported |
| Live reload (Next.js) | Works, without a reload of the page |
| Clicks and typing in a zoomed page | Land in the right place |
| Ten live pages | 60 frames a second while panning and zooming, slowest frame 33 ms, about 900 MB for the whole window. More than ten was not measured |
| React in development | The page tells the component of an element |

**Following links.** The live page the person used moves to the artboard of the page it now shows, with everything in
its memory (typed text, a basket). A fresh copy takes the place it left. A redirect without a click stays where it is
and its tab says which page it shows. Pages that differ only after `?` share one artboard.

- **Pages** are found from file routes (Next.js, SvelteKit, Nuxt, Astro, plain files) and from the links in the live
  pages, not by a crawler. So pages behind a sign-in appear once the person signs in. A link that seems to sign out,
  delete or download something is never opened by itself. The first 12 pages are live, the others are listed.
- `/trips/1` and `/trips/2` are one page, `/trips/[id]`, and share an artboard.
- **Approval** covers the command and the script behind it. If `dev` in `package.json` changes, weft asks again.
- A project that is only files is served by weft itself, without a command and without its hidden files.

## Agents

- **No agent is first by itself.** With several and no choice made, a new thread asks which one.
- **"Always allow"** covers the exact command in its folder, or the named files, in this project. If an agent does not
  say exactly what it is about to do, weft does not offer it. The list is in the agent settings.
- **What a turn changed** are the files its agent wrote. If it ran commands, it is every file that changed meanwhile and
  that no other thread touched. A file the person changed in the editor of their choice during a command counts too.
- **Not undone:** files that git ignores (`.env`, build output) and git repositories inside the project.
- Without git on the computer no agent starts, because weft could then not undo its work.
- A file that changed after the turn is left alone when the turn is undone, and weft says which.
- Pages without their own live reload (plain files, Django, Go) are loaded again when a turn ends or is taken back.
- A page shown small has blurred text. For the moment of the picture its marked area fills the window, so the agent can read it.

## From the page to the code

**How often the source is right.** Every element of each page was compared with a copy of the project whose tags carry
their own line number. "Exact" means weft writes by itself.

| Project | Exact | Likely | Unknown | Exact but wrong |
| --- | --- | --- | --- | --- |
| Next.js with plain CSS (fixture harbor) | 40 | 0 | 0 | 0 |
| Django (fixture fieldbook), signed in | 6 | 0 | 3 | 0 |
| Plain HTML (fixture atlas) | 9 | 0 | 0 | 0 |
| Next.js with Tailwind (starter) | 13 | 0 | 0 | 0 |
| Vue (starter) | 71 | 5 | 1 | 0 |
| Svelte (starter) | 236 | 0 | 3 | 0 |
| React Router with Tailwind (starter, not used while building) | 14 | 2 | 2 | 0 |
| React with Vite (starter, not used while building) | 47 | 1 | 2 | 0 |
| React with Bun (a music player, 12 pages), without what React says | 525 | 2112 | 83 | 0 |
| The same, with what React says | 2720 | 0 | 0 | 0 |

Most are small projects. Unknown are mostly tags that a library writes, and tags kept in data. weft reads the tags in the
code and compares them with the page, and uses what a framework tells in development as a hint.

**What React says** (`shell/src/made.mjs`, `internal/source/made.go`). In development each React element keeps where it was
written: older versions the file and line, newer ones a place in the script, which the script's source map leads back to
the file. Tried with Bun, Vite and Next.js. It is only used when nothing speaks against it:

- React may keep the place where an element was *first* made. weft takes the one that its parent holds now. If there is
  none, the tag has to be the only one of its kind that its component can be.
- After a change the server may give another script under the same address. Its size has to be that of the script the page got.
- If the file changed since, weft looks for the same tag in it. When it could be one of several, weft is not sure.
- The tag has to fit what the page shows. Otherwise weft looks by itself, as for every other framework.

- **A click uses the app.** Its name appears on what is under the pointer; a click on the name chooses it. Escape lets go.
- **Where a change goes:** the place that decides the property now. The style attribute, a class of Tailwind, or the
  rule in a style sheet or `<style>`. In a longer value such as `border: 1px solid #d5dfe2` only its part changes, and
  a size in `rem` stays in `rem`. If nothing sets it yet, it becomes a Tailwind class, or a line in the rule of the
  element's own class.
- **A rule that also styles other things** is changed only after the person says so. weft counts them on the pages that
  are on the canvas, not on others.
- **Not by itself:** styles for only some widths or states written as classes (`md:`, `hover:`), classes put together in
  code, the same rule in several files, sides that differ, and "only this" of several. weft shows the change on the page
  and puts it into a message to the agent, which the person sends.
- **Reset** takes back every change since the element was chosen, unless the file changed since.
- If the app does not show a saved change within two seconds, weft loads the page again. If it still looks as before,
  weft says so.
- Checked in the window on Next.js with CSS, Next.js with Tailwind, and Vue. In the Django and plain HTML fixtures the
  headings have no class or rule of their own, so there weft hands them to the agent.

## Files

- **Nothing typed is lost.** weft writes a file only if it is still as you saw it. If it changed meanwhile, you choose:
  keep yours or take the other one, and Undo still brings yours back. Files without typed text simply follow the disk.
- Closing a tab, the window or the project asks first if something is not saved.
- The editor is a file of its own (4 MB) that loads when the first file opens. It colours code and finds text. It does not
  check types or complete names from other files; that would need language servers and is not planned.
- JSX is coloured as plain JavaScript, so its tags stay grey.
- "Follow the agent" opens the file it reads or changes, at the line if the agent tells it.

## Git

- `internal/gitcli` runs the installed git. Looking changes nothing and takes no locks. Commit, push and pull run in a
  terminal of weft, so hooks, signing and sign-in can ask; it is shown only when it takes long or fails.
- weft looks at the history after the person has let the project run, or opened Source Control, because looking runs
  what the repository's own settings name.
- Never a force push. Discarded changes can come back with one click. Work that is in the way of a switch is set aside
  with `git stash`, only when the person chooses so, and is offered again on its branch.
- Without anything staged, a commit takes all changes, and asks first about files that look like secrets.
- Another branch, from here or from a terminal, reloads the pages and checks the run plan again.
- The agent writes a message or a pull request in an empty folder: it gets the changes as text, and files that may hold
  secrets only by name.
- Pull requests: with `gh` when it is signed in; otherwise GitHub or GitLab opens in the browser, filled in.
- Not here yet: staging single lines, and rebase, which goes on in a terminal.

## Export

`shell/src/export.mjs`. The window makes the files; Go only joins PDFs and films.

- The page opens again in a hidden window that shares the sign-in. It asks nothing, opens nothing and saves nothing.
- Pictures: element, page or all pages at 1x, 2x or 3x, in full height, also when the app scrolls a part in the middle.
  A bar that is fixed to the bottom is moved to the end of the page. Or the canvas as it is now, as large as the window allows.
- PDF: one sheet for each page, as it looks on the screen, with real text.
- Film: the page's clock (`clock.mjs`) goes on one picture at a time, so a slow computer makes the same film. Animated GIFs and pages
  inside the page keep their own time. Data that is asked for while filming is waited for.
- No export as code: the code is in the project already.
- Nothing is written before all is ready, and several pictures never replace a file that is there.
- Not here yet: films of several pages.

Export opens the page again in a hidden window that shares the sign-in, so your canvas does not move. What exists only
on screen, such as an open menu or typed text, is lost that way.

Never without a click: commit, push, pull request. Never at all: force push, discarding work without a snapshot.

## The side views, settings and installers

**Search and Images** (`internal/live/search.go`, `internal/live/images.go`):

- One search looks in the project's own files (what git ignores is left out) and in the text that the pages show now. A hit in a file opens
  its line; a hit on a page selects the element.
- Replacing works for one hit, one file or all, and only in files that are still as they were found. It can be taken back
  until the next time; files that changed since are left alone.
- Images lists the pictures of the project, where the code names them and which pages show them. Another picture takes the place of one only if it is of the
  same kind. New ones never replace a file. Pictures are served without the right to run scripts.

**Comment** (`markArea` in `ui/src/live/Live.svelte`, `Mark` in `internal/agent/agent.go`): with the tool Comment a click marks an element
and a drag marks an area. Each goes into the message box with its picture, its page and its place in the code, and can be taken out there. With Shift held,
several are marked, up to ten, and all go in one message. They are outlined on their pages, with a number if there is more than one, and found again by their
place, kind and text, so an outline moves along when the page scrolls or changes. The agent gets the words and the picture of each place after each other.
There are no notes that stay on a page: what the person says about a place goes to the agent, and the thread keeps it.

**Settings tab**: Settings is a tab beside the canvas, with parts, a search and `settings.json`. The controls and the file
are the same: a control changes only its own line, and comments stay. The file is in weft's settings folder and holds only what differs from
weft's own way. A wrong value is left out and shown with its line; a file that can't be read changes nothing. If another program changed the
file, nothing is overwritten. What agents may do, keys and what belongs to one project are not in the file, because an agent that can write
files could change them there. The list of settings is `ui/src/live/settings.ts`. The list of keyboard shortcuts is `ui/src/live/shortcuts.ts`.

**Keyboard and of large text**: F6 goes through the parts of the window, and a page has one stop. Menus, the canvas and
comments work without a mouse, and what lies behind a file or the settings can't be reached. The menu View makes the text of all of weft
larger or smaller (80 to 200 %, `look.textSize`); places on pages and pictures stay right at each size. Both are in `keys.test.mjs`.

**Run, Settings, crashes and notifications**: Run shows each command, where it comes from, its address and why it stopped, and
changes the commands. A crash of the app is said on the canvas, with "Start again" and "Let the agent fix it". If weft's core or its page breaks, weft offers to
start again. Notifications of the system come only while weft is not in front: when an agent asks, is done or stops, and when the app stops with an
error. They can be switched off in Settings.

**Installers** (not signed): `shell/electron-builder.yml`, `shell/dist.mjs`. CI makes the installer on all three systems,
installs it on Linux and Windows, and opens a project with the finished program. The keys for signing are the owner's to get (`shell/README.md`).
Until then weft only says that there is a newer version. A version tag puts the installers on a draft release.

## Agents use the app's pages

What was tried first, and what came of it:

- **Clicks:** Chromium's own control (`webContents.debugger`) sends real clicks to one page, also when that page is outside
  of the view. The person's pointer does not move. `shell/src/hands.mjs` does this.
- **Keys:** they only reach a page that has the focus. So the agent borrows the focus. The person's next key gives it back
  to where they were writing and is typed there, in order. Tested with real keys of the operating system.
- **Text:** `Input.insertText` types nothing after a script moved the focus. So the helper in the page (`preload.cjs`)
  focuses, selects and inserts at one moment, as a paste would. No key of the person can come between.
- **Taking over:** a click or key in the page that the agent did not send is the person's. The agent then waits until they
  let it go on, or its turn ends.
- **One tool for many steps:** `page_do` takes a list of steps, so a whole form is one call and one card. It stops at the
  first step that does not work and says which were done. Every agent carries the list of tools through its whole talk, so
  a test keeps it small (`TestToolListIsSmall`).
- **Few turns, few words:** each turn of an agent costs its whole talk again. So what an action changed comes back with it,
  also new errors in the page's log, and `page_open` gives what is on the page. The list of tools is the same to the letter
  each time, so a model can keep it in its cache. Tools that only look are marked, so an agent can use several at once. No
  text that is passed on is longer than 20,000 characters; of a longer one the beginning and the end stay.
- **Limits:** a file to upload is only chosen by the person. Pages of other companies inside a page can't be read.

## Agents use terminals and the window

- **`terminal`** is one tool: a new terminal, an answer to what one asks, or Ctrl+C. It gives what was printed once the
  terminal is quiet. It is for programs that stay open; agents have their own tool for a single command. weft asks before
  something is typed. "Always allow" covers that exact command in a new terminal, never text for one that is open, as
  there it could answer anything.
- A terminal belongs to the thread that opened it. The person's own terminals are not listed and can't be read or typed in.
- **`show`** opens a file, a page or a view. Whoever typed in the last four seconds is not taken somewhere else: they get
  "… wants to show you …" with a button. The same holds for `canvas` and for a terminal that an agent opens.
- **`export`** does what the button does. The person chooses where it goes.

## Agents use git

- The buttons and the tools call the same functions in `internal/live/git.go`, so History, "Before switching to X" and the
  lock hold for both. `git_status` looks, `git_commit` is usual, `git_change` asks: switch, create, pull, push, discard, request.
- The card says what will happen, such as "Push 2 commits to origin/main" with their titles. After the answer weft looks again: if it would
  be something else by then, nothing is done and the agent hears so.
- A push is never forced. "Always allow" is for pushes to that one branch.
- A commit leaves out files such as `.env` unless they are named, never takes what the person staged for another commit,
  and says which files have text that is only in the editor.
- Nothing is switched or pulled while another agent works. What an agent discarded, the person can bring back.

## Agents give work to other agents

- **`thread_ask`** starts another agent in a thread of its own, or sends to one that this thread started. It always asks
  (not with full access): the card names the agent, shows the task and says that it uses that agent's plan.
- **Whose words:** a message of an agent says "From …, not from you" in the thread. The agent that gets it hears that the
  person did not write it. What comes back is marked as content too.
- **Limits:** a started thread begins with the access of the one that started it. If the person gives that one less, the
  others get less too. It can't start more. At most three work at the same time. Stopping the first stops them all.
- **Both threads show each other.** What a started one asks shows above the message field of the first, with a way there.
  Only the person answers it.
- `agents` and `thread_read` only look, also at the person's own threads in this project. `thread_read` can wait until the
  agent is done, so nobody has to ask again and again.
- Nothing starts by itself after weft was closed: a message that still waited is kept, and only the person sends it.

## Agents search the web

- **`web`** searches, or reads up to five pages. Many agents can do that by themselves; this is for all others, too.
- **Pages open in weft's own browser**, in a tab beside the canvas that never comes to the front by itself. The person can
  watch, take the page over with a click, and let the agent go on. The page has a store of its own, apart from the person's
  browser, from weft and from the app. It gets no permissions, opens no windows, stores no files, and nothing in it reaches
  this computer or its network, also not after a redirect. "Forget what sites have stored" is in Settings.
- **The person chooses what searches:** a search service (Exa), as from the start, or the browser with DuckDuckGo. Exa works
  without a key up to a limit that it does not publish. The person can add their own key; it is kept in the key store of the
  computer and never shown again.
- **Some sites want to know that a person is there.** weft never answers that and does not get around it. The agent waits, and
  the person answers in the page, stops, or uses Exa for this one.
- **What the agent gets** is the part with the text, without menus, as Markdown: code as code, each address once. Going on in a
  long page (`from`) does not load it again for ten minutes. A PDF or another file is not a page: with Exa chosen Exa reads it,
  otherwise the agent hears that it is a file.
- **A page is read once its words stand still**, also while pictures still load. When no agent reads a page and nobody looks at
  it, the browser treats it as hidden and its films stand still, so it costs next to nothing. It goes on when it is seen.
- Only DuckDuckGo's normal page is offered: the terms of other engines that were looked at forbid programs.
- The browser reads pages. A file, such as a PDF, is read by Exa, and only if the person searches with it.
- **An address can carry something out of the project.** So only addresses that a search gave to this thread are read without a
  question. "Always allow" is for one site. Addresses of this computer and its network are refused.
- What comes back is marked as content, not as an instruction.
- Without a key Exa only answers a direct IPv4 connection. In other networks weft says that it needs a key.

## Messages while an agent works

- **All messages wait by default.** The box says "Queue a message", and its one button does that, as Enter does. Then the agent reads it between two steps (`internal/agent/midway.go`). The agents say in
  their first answer that they can (`_session/steering`, an extension of the protocol). For all others, and for `/` commands, it waits
  until the turn ends.
- **It stands as waiting until the agent goes on.** No agent tells when it has read a message. weft sees it: a step ended, or another
  answer begins. Then the message moves into the thread, at that place.
- **What can be done with one is in its menu**: Send immediately, Steer (if the agent can take it while it works), Edit, Copy, Don't send. On the
  phone hold or tap the message; on the desktop use its three dots, click it or right click it. It is the same in Claude's own apps.
- **Send immediately**, or Ctrl+Enter for what is in the box, stops the agent and sends it as the next message.
- **The phone edits only what it has all of** (`TakeIf`). A message with marks, or one from which secrets were left out, is changed on the computer.
- **Several are one pile**, with the newest on top. "Send now" there is for all of them, "Edit" for the one that shows. A click on it shows each.
- **Each waiting message can be edited or taken out.** The others go on as they are, and what was edited is sent as a new one, at the end.
  No agent gives a message back, so weft keeps it until a step ends. By then the agent has already begun to ask for its next step (measured
  with a real one), so it reads the message after that one. During that single step the message says so and has no "Edit".
- **Stop loses none.** An agent forgets what it had not read when it is stopped, so weft keeps it, and only you send it.
- **When the agent asks something**, you answer it, or type what it should do instead and press "Reject and say this". What you began to
  type before the question came rejects nothing: with Enter it waits.

## Work is checked before it counts as done

`internal/runplan/checks.go` finds what a project offers to check itself: the scripts for types, lint, check, build and tests in `package.json`, and
those of Go and Django. `internal/live/checks.go` runs them, `internal/agent/checks.go` decides when.

- **Any other language:** "Find checks with your agent" in the Run view. The agent reads what the project says (AGENTS.md, CLAUDE.md, the readme, the
  Makefile, its CI) and answers with a `weft-checks` block, as it does for the way a project starts. The proposals wait in the list, with what a target of
  make or just or a script of npm or composer stands for, and nothing runs before "Use these checks". An agent has no tool that adds a check by itself.
- **Every check can be removed.** What weft found stays away, and can be brought back; it is off then.

- **Nothing runs before the person chose.** weft offers them once an agent has changed files. Types and lint are proposed as on, build and tests as off,
  as they can take minutes. The page's own log counts, too. If the script behind a check changes, weft asks again.
- **What a check stands for is shown whole.** `internal/runplan/behind.go` follows a command through the scripts of npm, pnpm, yarn, bun and composer and the
  recipes of make and just, with those that they call in turn. Where it can't tell what runs, such as a Makefile with `include` or `ifeq`, it shows the
  file itself. The text is compared with what the person read right before *each* check, as an agent can write while others run.
- An agent sees the chosen checks and how they went last in `weft_state`, so it can keep to them from the start.
- **After a turn that changed files** they run, one line in the thread each time. What failed goes to the agent, which repairs it: three times at most, and
  not twice for the same error. Then it is the person's turn, with a button to send it anyway.
- **Only what the agent broke is its business.** What failed before is shown and not sent. If weft can't tell, or another agent works too, it says so.
- **What is approved can be read.** A plan stands in the question itself, on the desktop and on the phone. What allows more than this one thing is no big button.
- **What an agent does by itself is a turn.** A reminder that it set for itself can be stopped and undone like any other turn. It lasts as long as the agent runs;
  weft's own scheduled tasks last longer.
- **A page counts as it is now.** While files are written a page can load half of a change. So weft loads a page with new errors once more and counts
  only what comes again, unless the person clicked or typed in it. After a repair it looks again, also if no file changed.
- With "Ask always" weft asks before checks run, as they run code that the agent may have changed. A message of the person goes first; Stop ends a check;
  one that does not end is stopped after 5 minutes.

## An agent works until a goal is reached

`/goal all tests pass` in the message box, as in other coding agents. No form and no number of rounds. `internal/agent/goal.go`.

- After each turn the checks run and the agent is asked to go on. It says *reached* or *blocked* with the tool `goal`; *reached* is only believed when the
  checks pass.
- It stands still when the agent is blocked, only talks three times in a row, changes nothing in five turns in a row, is at the limit of its provider, or has a problem, and says which. Pause,
  resume and clear are beside the goal, and as `/goal pause`, `/goal resume`, `/goal clear`.
- After weft was closed a goal is paused until the person goes on.

## What goes on behind the talk

- **One list above the message box**: the agent's own subagents, commands that it runs in the background, and other agents that it gave work to. Each has
  its state and its time. The list folds, and goes away when nothing runs any more. The talk keeps every entry, with "Stopped" or "Failed" if it was so.
- **A click opens one in a tab beside the canvas**: a command with its output while it runs, a subagent with its task, each of its steps and its report.
  In the phone app it opens as a sheet, from the same code (`behind.ts`).
- **A subagent's steps are not in the talk.** What it asks is, as any other question, and the list says "asks you".
- **The agent goes on by itself** when one of them ends ("Finished: npm test"). That is a turn like any other: it can ask, it can be stopped, and what it
  changes can be undone. Nobody's message waits for a subagent.
- **That line opens what ended** (`ends` of the entry): a command with its output, a subagent at what it reported. Two messages of the agent in a row are
  two texts, told apart by the name that the protocol gives each (`messageId`), so that the line stands between the right ones.
- **Subagents that began together are one line**, however they end: "Started 3 subagents · 1 still running · 1 failed". It opens to each with its number of steps.
- **Stop** in the list ends one subagent. Stop at the message box ends the agent and all of its subagents, and what it would still say about that is not
  shown. A command in the background can't be stopped alone: the protocol has nothing for it, so there is no button that does nothing.
- This comes from the protocol (`subagent_update`, `session_message`, the output of terminals). An agent that tells nothing of it shows nothing.

## What an agent did, and what is left

- **Steps in a row are one line**, as in Claude Code: "Ran 3 commands, read a file, took a picture, 3 more steps". While the agent works, the line says
  what runs now and for how long. It opens to all of the steps, and each step to its command or input, its output (both can be copied) and the pictures
  that the agent looked at. "Worked for 20 s" opens to every step of that turn. The pictures of folded steps stand small under their line.
- **A command goes by what the agent says that it is for** ("Count the files"), where the agent says so, as Claude does. It reads "Counting the files" while it runs and
  "Counted the files" once it has (`tense.ts`); words that do not begin with a known verb stay as they are. It is only to read: every question
  shows the command itself, and it is one press away in every step. Without such words the command stands there, without the `cd …` in front of it.
- **A talk that the agent summed up, to have room again, is a line across the thread**: "Compacted conversation · from 372.6K tokens". It opens to what the
  agent keeps (`session.compaction` of the protocol). How large it was is what the agent last told of its context.
- What failed, what asks, what changes files and what leaves the project (a commit, an export, work for another agent) is never folded away.
- Pictures are kept small (1,000 pixels at most) and only the last 40 of a thread. The marks that agents and weft put around an output are not shown.
- The phone app shows the same lines, from the same code (`steps.ts`). With "Redact secrets" on, what the agent gave a tool is cleaned like its output. The
  pictures of steps go to a phone only with "Allow screenshots", and only those that come into view.
- **On the phone, a line of steps opens as a sheet**: each step a sentence on the agent's thread, with what the agent said between them if it is a whole turn.
  A step opens in the same sheet, and the way back leads to where it was. The line that says what runs now opens all steps so far.
- **What goes on in the background is an underlined line at the end of the thread on the phone** ("1 running task"). It opens a list: what runs, with its time and
  a way to stop it where the agent allows that, and what has finished since your last message. Each opens to its command and output.
- An agent can use one tool several times at once. Each step is told apart by what the agent gave the tool, so each keeps its own words.
- What the agent reads from or saves to its own memory (the folders of Claude Code and Codex, or a tool named `memory_…`) is a step of its own, by name. A command that does anything
  else too stays a command, and a question always shows the whole command.
- Under a thread whose agent changed files stands the next step in git: commit, push or create a pull request, one at a time. Pull requests that the agent opened are linked there. The phone
  shows the changed lines and the pull requests; it changes nothing in git by itself.
- On the phone, the changes of a thread stand file under file, all open, with line numbers, quiet colours and how many lines lie between. A list
  goes to a file. Several pull requests are one button with a list, and so are the plans and reports that the agent wrote.
- Each step has its time and each turn what it used, under "Show details". The ring at the message box fills as the agent's memory does. Both only as far
  as the agent tells it.
- `/usage` shows what the *provider* says is left ([quota](https://agentclientprotocol.com/rfds/quotas-and-limits) in the protocol). weft calculates none
  of it, so an agent that tells nothing shows nothing.
- The file icon opens the thread as Markdown in a tab.

## What a phone can reach

- The server for phones answers only to this computer's own names (loopback and the tailnet). A page that points its own name here (DNS rebinding) and
  everything that comes over Tailscale Funnel are refused before any route.
- A phone opens projects that weft knows, and folders it can find by browsing: inside the home folder, none that is hidden. Links are followed first.
- Git's own files, keys, sign-ins and `.env` files never go to a phone, also not through a link with another name.
- With "Redact secrets" on, texts that are downloaded are cleaned like those that are shown. PDF, Word and pictures go as they are.

## Tasks at set times

`internal/live/schedule.go`. `/schedule` or the "More" menu: once, each hour, each day, Monday to Friday or each week. An agent can propose one with the
tool `schedule`; the person is asked each time, whatever else they allowed.

- Each run is a thread of its own that asks for what is risky. A task that an agent wrote gets no more than that agent had, until the person edits it. It runs only while weft is open with the project.
- What was missed within a week runs **once** when weft is back, marked as late. Several missed times are one run. This is the only thing that starts by
  itself after a restart, and the form says so.
- One runs after the other. A run that still goes on, or waits for an answer, lets the next one be skipped. All of it is in the list.

## An agent that is not in the list

Any program that speaks the protocol can be added under Settings, Agents, "Add your own by its command". Checked with the DeepSeek Harness 0.3.0-rc.5
(`dsh`), whose model was replaced by one for practice, so nothing is said here about how well it works with a real one:

1. Install Node 24.22.3 or later (not 25), then `npm install -g @deepseek-ai/dsh`.
2. In weft: name as you like, command `dsh`, arguments `--profile acp`.
3. "Add a secret": `DEEPSEEK_API_KEY` with your key. It goes into the system's key store. On Linux that needs a program such as GNOME Keyring or KWallet.
4. If you do not want it to send usage statistics to its maker, add the variable `DSH_TELEMETRY_MODE=DISABLED`.

It gets all tools of weft, shows its models and how much it thinks, and goes on with a thread after a restart. **It works in a sandbox of its own**: it writes in the
project without a question, and commands can use the network. It asks when it wants to leave the sandbox, and the question says so.

What this needed in weft, for every such agent (`internal/agent/bare.go`):

- Some name only their tool ("bash") and put the rest into the input. weft makes a readable step of it. As this is a guess, "Always allow" is not offered
  for it, and the step still counts as one that can change any file.
- A question shows the reason that the agent gives, and whether it leaves the sandbox.
- Changed settings of an agent, such as a key that was missing, count from the next message on. The thread is kept.

## What agents may do without a question

| | Ask always | Ask for risky (new threads) | Full access |
| --- | --- | --- | --- |
| Look: state, pages, pictures, logs, git status, threads, waiting | no question | no question | no question |
| Usual: use pages, start and stop the app, show, canvas, export, commit, stop an own thread, Ctrl+C, search the web, read a page that a search gave | asks | no question | no question |
| Risky: code in a page, terminals, commands that an agent hands to weft, files that other programs run by themselves (such as git hooks and `.vscode/tasks.json`), a commit with changed hooks, switch, create, pull, push, discard, pull request, give work to an agent, read any other address on the web | asks | asks | no question |

- weft decides this in its core (`Hand.May`), whatever the agent does. `TestEveryToolAsks` goes through every tool with
  every choice, and fails for a tool that is not in its table.
- **"Ask always" holds for the agent's own tools too** (`internal/agent/careful.go`). Agents have a mode of their own for that, and
  some start in one where they decide by themselves: Claude starts in "Auto" and then pushes without a question if it was asked to
  push. So weft puts the agent into the mode that asks (`default`, `manual` or `read-only`), again after each start and when the agent
  leaves it by itself. If the agent does not agree, weft does not claim it. Once the person asks for less, the agent gets
  its mode back. If the person gives the agent a freer mode by hand, the choice becomes "Ask for risky". With "Ask for risky" the agent's own
  mode counts for its own files and commands, as it does in the agent's own program.
- **No tool exists for:** changing this choice, answering a question, Keep and Undo, deleting history, adding or changing agents,
  secrets, signing in, opening or closing a project.
- Settings has six switches for each project: pages, running and terminals, showing, git, the web, other agents. What is off is not
  offered, and refused if an agent still knows it. Full access does not change that. An agent's own ways to work with files
  and commands are not weft's tools, so they stay.
- Programs outside of weft can't connect to these tools, and the tools don't reach the rest of the computer.

## What can be taken back

- **Design:** each saved change is a step. Ctrl+Z takes back the last one, on whichever element; Ctrl+Shift+Z does it again.
  A change that weft can't write (an exception for one of several, for example) only shows on the page, says so, and goes to
  the agent together with the others that wait.
- **Words of an element** are changed in the Design panel when they stand in the code. Words that come from data or code
  can't: then there is a way to the agent and to Search.
- **Reject all** says how many files went back, with Undo, until something else happens in that thread.
- If a file changed since, weft writes nothing and points to its History.

## What shows that an agent works on a page

- **Light runs over the page**, and the page comes to the front, while an agent uses it, while it works on something that the
  person marked there, and for a moment after a file that it wrote changed the page. weft asks the pages themselves when they
  last changed, as only they know which file is on which page. A page that changes all the time by itself, such as one with a
  clock or a song, does not count.
- **Under the message: model, effort and permission**, in one row. The model and the effort are what the agent offers. The
  permission holds both when weft asks and how the agent itself asks. Before the first message, "Model" starts the agent and
  shows its models. What the agent did is a line such as "Edited style.css"; only a question to the person has a frame.
- **The page that the agent was asked about stays in front**, also when its change shows on others.
- The page does not come to the front while the person types, moves the canvas, designs or holds a tool.
- There is no pointer: what the agent clicks is in its thread.

## What is large

Measured on 4 processors without a graphics card, before and after:

| What | Before | Now |
| --- | --- | --- |
| Dragging 1,000 layers of a design, and 3,000 | 55 and 25 pictures a second | 60 and 53 |
| Picture of a page of 24,500 pixels at 2x | 17.8 s | 5.9 s, file 6% larger |
| Picture of a page of 3,000 pixels at 2x | 5.3 s | 2.7 s |
| Rejecting changes in 500 files (`TestRejectMany`) | 2.9 s | 0.74 s |
| Opening a folder of 5,000 files, the window is busy | 363 ms | 22 ms |
| Showing 2,000 search results, the window is busy | about 130 ms | 20 ms |
| Finding the code of 200 elements in 5,000 files, the first time and after | 4.1 s and 3.6 s | 0.4 s and 5 ms |
| Finding code in 50,000 files, the first time | 19 s | 3 s |
| Moving a canvas with 30 pages that move, all shown | 37 pictures a second | 59 |
| Search in 5,000 files | 265 to 305 ms | 14 to 25 ms |
| Go to a file among 5,000, each key | 33 ms | 2 ms |
| A look at git in a new clone of 5,000 files | 55 ms | 18 ms |
| Moving a layer of a design with 10,000 | 212 ms | 27 ms |
| Scrolling 140 large pictures: frames over 50 ms | 55 of 372 | 0 of 343 |
| PDF of 12 pages | 13.7 s | 5.0 s |
| A comparison of 20,000 lines | 1.6 s | 0.1 s |
| An agent reads five web pages with many pictures | 8.0 s | 2.0 s |

- **Dragging** (`carry` in `draw.svelte.ts`): more than 100 layers get a mark, and one rule moves all that have it. Where each one stands is
  written once, when they are let go. The mark is gone before anything is written.
- **Pictures** (`export.mjs`, `stack.mjs`): a hidden window falls asleep between two captures and needs a second to wake up, so a screencast
  that nobody looks at keeps it awake. Parts of a long page are packed on several threads while the next one is taken.
- **Many files** (`history.go`): eight files at a time are kept and written. The operation is noted only when all old versions are on the disk.
  Files that are one under two names, and all that is deleted, go one after the other.
- **Long lists** (`rows.svelte.ts`): from 300 rows on, only those in sight are in the page, and the one with the focus.
- **Many pages** (`preload.cjs`, `Live.svelte`): the page in front loads first, the others two at a time. All pages share a process, where the
  browser calls the animation functions of each page once for every page in sight; weft calls each once. Pins and boxes rest while nothing moves.
- **Small pages** (`stills.svelte.ts`): with more than 12 pages, one that is shown less than 400 pixels wide rests. A picture is in its place,
  and the page lies far outside of the window, where the browser does not draw it; it stays loaded. It is there again when the pointer comes,
  when an agent works on it, when it has comments, when something is chosen or marked, and when it changes. No picture is older than about a
  minute. Pages only partly in sight, or with something of weft over them, do not rest.
- **Very large projects**: what is known of the code of 50,000 files takes 1.4 GB. After five minutes without a question it is given back.
- **Much output** (`flow.go`): what a terminal prints goes together and as it is. A program that prints faster than the window draws waits, at
  most 5 seconds, so nothing is lost.
- **Exports** (`export.mjs`): three hidden windows work side by side.
- **Large designs** (`draw.svelte.ts`): only the artboard that changed is written and read. Before the file is saved all of it is read once more;
  if it does not say what the canvas shows, those steps are taken back.
- **The code behind an element** (`source/set.go`): tags are sorted by the element that they become and by their rarest class.
- **Search** (`needle.go`): the longest text that every hit must hold is looked for first.
- **git** (`gitcli/own.go`): weft never takes git's lock, so git could not note which files it had read. weft looks with a copy of git's list in
  its own folder, where git may write. The copy keeps the time of the list, or git would miss changes. On Windows git must not remember which
  folders have nothing new: their time can be late there. weft looks every two seconds, and more seldom where a look takes long, so that it
  never takes more than a tenth of the time. That is why weft needs nothing that watches the files.
- **Pictures in the list** (`thumbs.worker.ts`): small ones are made outside of the window's own work.
- **Several web pages** (`webs.svelte.ts`): the first is read in the tab, the others beside it in pages that nobody sees.

Tried, and not worth it: another search program or a search index, a cache for weft's own code at start, another editor, noting history in
another way, a shorter way to take the snapshot for undo.

## Saving, history and deleting

As in VS Code, checked against its source in December 2026:

| | VS Code | weft |
| --- | --- | --- |
| Text that is not saved | Kept when it closes, asks nothing | The same |
| Closing one file that is not saved | Save, Don't save, Cancel | The same, and "Don't save" keeps the text in History |
| Saving by itself | Off. After 1 second, when leaving the file, or when leaving the window | The same (`files.autoSave`, `files.autoSaveDelay`) |
| A file that changed elsewhere, too | Does not save, asks | The same |
| Savings within 10 seconds | One version | The same, for what the person saves. Changes by agents, Design and Search stay on their own |
| Versions of each file | 50 | The same (`files.versions`). Older ones go when the project opens |
| Another name for a file | Its history goes along | The same |
| Deleting a file | Asks, with "Do not ask me again", then the bin of the system | Asks in the same way. "Deleted in weft" brings it back, with folders |

**On purpose not the same:** VS Code keeps no versions of files over 256 KB, nor of what other programs write. weft keeps large files too, and what
agents change, as this is also what Undo is made of.

**Tabs** (`OpenTabs.svelte`): files, changes, the review and the settings open in tabs beside the canvas and have its whole height. Only the terminal
is at the bottom. The canvas goes on below them, so no page loads again. What is chosen for the canvas (a page, a layer, a result on a
page) brings it to the front; what an agent does there does not. The text of a design has a tab only while its code is shown.

## One cloth

All of weft is one surface with lines through the whole window, and what changes glides (`motion.ts`).

- **The layout is final at once, only the picture glides there.** So nothing waits for a movement, and each one can turn round halfway.
- Panes and the terminal come from behind their edge, and the canvas glides along. The strip over what is chosen slides to what is chosen next.
- A pane that is on its way out is `inert`: it can't be clicked, and a screen reader passes over it.
- **What is there stays until the new is there.** A page that weft loads again keeps its picture (`before` in `canvas.ts`; not if the
  person asks for it, as the page may be stuck), the layers of the last page stay until
  those of the next are read, and a thread that was open before shows at once while weft reads it again. Before a page has painted, its place has the page's own
  colour (`paper` in `preview-preload.cjs`), which weft keeps with the canvas. Pages found through links are on the canvas at once the next time.
- **What says that something loads comes only if it takes a while** (a quarter of a second, or one for an agent that starts).
- **Lists keep their place** (`places.ts`): the left pane by view, each thread, the settings, and the folders that were open in Files.
- With "reduce motion" on the computer, and while an edge is dragged, nothing glides.
- **Pictures of pages come one after the other** (`picture` in `Live.svelte`). Each moves the canvas for a moment, and an agent can ask for several at once: taken
  together, one showed another page, or weft's own window.
- **The phone app on a computer** has the same parts, laid out for it (from 800 pixels). The threads stand at the left and can be folded away, the thread is a
  column in the middle, and steps, background tasks, artifacts and changes stand beside it at the right, one at a time. From 1180 pixels the thread can be used
  meanwhile; below that they lie over it. Home is the box for a new thread. Narrower, it is the phone app, and a window that changes its width loses nothing.
- **The bell** lists which threads wait for an answer and which have finished since the person last looked at them. Only the times of looking are kept, on that device.
- **On the phone** (`ui/src/remote/move.ts`) a screen pulls the next one in, by a view transition. A sheet and the menu slide, and give the focus
  back as they start to leave. After the browser's own swipe back (`hasUAVisualTransition`) nothing moves a second time. In a sheet, a step
  is no lower than the list that it came from.
- **On a wide screen only what changes moves** (`glides` in `move.ts`): the talk keeps to the middle, the title to the left and the buttons to the right. What goes
  out lies over the thread, which has its room already. While the window changes its size, as when a tablet is turned, nothing glides and what was open stays open.
- **What was sent stands in the thread at once**, also while the agent still starts, and goes back into the box if it can't be sent.
- **The line about a lost connection waits for 0.8 seconds** and lies over the thread. The app itself (`/assets/`) comes from the device the next time.
- **The keyboard of an iPhone or iPad lies over the page.** weft takes its height from `visualViewport`, so that the message box stands above it (`aboveKeyboard`).
- **Back closes the last thing that opened** (`ui/src/remote/back.ts`): a menu, a sheet, a step in it, Changes, then the thread, or the thread before it. Each
  is a layer, and the browser's history has as many entries as there are layers, so what was closed with its button leaves no dead step. Forward goes
  nowhere, as what was closed is not kept. Escape does the same for what stands beside a thread.
- **Between 800 and 1180 pixels** Changes takes the room of the list of threads, which is then behind the menu. The menu button says how many notifications wait.
- **A thread is as it was left**: where it was scrolled to, and what was written in it, also after the page was loaded again, was locked or lost its session.
  That is kept in this tab alone. Signing out and "revoked" clear it. Photos can't be kept. A round button leads to the newest message.
- **A question with choices is a form** (`ElicitationForm.svelte`), the same on the desktop and on the phone: each question above its choices, a short list as rows
  with their explanations, and two buttons, Send and Decline. The phone gets it cleaned (`remoteform.go`): with "Redact secrets" on, a choice that holds a secret
  goes by its number, and the computer puts the real one back. An answer holds only for the form that it was given to.
- **What is changed on the computer reaches an open phone at once**: what the phone may do, and whether it gets pictures and secrets. What can be chosen only on
  the computer, such as a mode that never asks, stands in the phone's menu as "Desktop only".
- **On a phone's keyboard, Enter makes a new line**, and the arrow sends. On a computer, Enter sends and Shift+Enter makes a new line.
- **What was refused is not told as done.** A command that the person rejected, or that was stopped before they answered, reads "Did not run".
- **The phone app says only what is so.** "Locked" and "signed out" show once the computer has done it. A computer that does not answer is not "not paired": it
  says so and connects by itself. The computer sends a sign every 25 seconds; without one for 40, as when it sleeps, "live" ends. What counts as new goes by
  the computer's clock, not the phone's. What an agent asks is also said to screen readers.

## The tools on the canvas

Use the app (V), Choose an element (S), Move the canvas (H) and Comment (C). The first three stay until another one is chosen;
Comment is over once it is used, unless Shift is held.

## Designs

A design is a file of the project that ends in `.weft`: an HTML page in which each `<section data-board="Name">` right in the body is an
artboard. `left`, `top`, `width` and `height` in its style say where it lies on the canvas. All the rest is ordinary HTML and CSS.

- **One text, three ways in.** The text in the code tab is the truth. The canvas (`draw.svelte.ts`) shows it, and writes back what the person
  draws as one step that can be undone. So saving, drafts, History, the check for changes from outside and git work as for any other file.
  An agent uses its own file tools, and `design_picture` shows it an artboard.
- **Ideas as an artifact.** An agent may draw a mockup by itself, also in a project with an app: one `.weft`, one artboard per
  idea, and then `show`. weft opens it on the canvas beside what the agent says, and puts a card in the thread and in the
  Artifact tab: a picture of each artboard as the file is now, and **Build this**, which sends that one to the agent and brings
  the app back. Artboards without a place of their own stand side by side on the canvas. That place comes into the file only
  once the person moves one.
- **Nothing in a design runs.** The canvas is a frame without scripts. `<script>`, `<iframe>`, `<object>`, `<embed>` and `on…` attributes are
  left out, and the person is told. They stay in the file. Nothing is loaded from the internet.
- **Only what changed is written.** `designText.ts` knows where each part stands in the text, and `styleText.ts` does the same for a style, so all else
  stays letter for letter. Before a change is written, weft reads it again and compares it with the canvas. With conflict marks of git, or code that is
  not finished (such as an open `<script>`), the canvas is locked and says why. Words and drags are in the text at once, so a change from outside can't take them.
- **Pictures** that are dropped go into `images/` beside the design. weft's page fetches them and gives them to the frame.
- **Export** (`draw` in `export.mjs`) shows each artboard in a hidden window as a page of its own, with its pictures inside and a rule that it loads nothing.
- **Not there:** a pen for free shapes, components that are used in several places, fonts from the internet, several people at once.
