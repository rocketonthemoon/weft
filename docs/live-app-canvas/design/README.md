# Design files

The design of the live app canvas: ten screens that belong to one working mockup.

| Folder | What it holds |
| --- | --- |
| [images](images) | A picture of every screen. Start here |
| [screens](screens) | The ten screens as `.dc.html` files |
| [source](source) | The parts the screens are built from |

The screens need the design viewer to run. Opened directly in a browser they stay empty, because the viewer's own
script (`support.js`) is not ours and is not included.

Build the screens again after a change:

```sh
python3 docs/live-app-canvas/design/source/build.py docs/live-app-canvas/design/screens
```

`source/parts/11-panes.html` and `11.css` are written by `source/gen11.py`. Change that file, then run it first.

The mockup is a drawing of the behaviour: agents, commands, exports and git are simulated.
None of this code goes into weft.

Icons: [Codicons](https://github.com/microsoft/vscode-codicons) by Microsoft, CC BY 4.0.
