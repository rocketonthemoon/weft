# Third-party skills

The weft plugin bundles these skills from other projects. Each folder keeps its original licence file; the weft
skills (`weft-*`) point to them for design judgment.

| Folder | Source | Commit | Licence | Changes |
|---|---|---|---|---|
| `skills/frontend-design` | [anthropics/skills](https://github.com/anthropics/skills) `skills/frontend-design` | `c82f95bc9d46711013adb11f692bcd915f559ce0` | Apache-2.0 (`LICENSE.txt`) | None |
| `skills/impeccable` | [pbakaus/impeccable](https://github.com/pbakaus/impeccable) `.claude/skills/impeccable` | `1139187a15c7177f082f1f9ab3f0ca08affa8773` | Apache-2.0 (`LICENSE`, `NOTICE.md`) | None |
| `skills/ui-ux-pro-max` | [nextlevelbuilder/ui-ux-pro-max-skill](https://github.com/nextlevelbuilder/ui-ux-pro-max-skill) `.claude/skills/ui-ux-pro-max` | `425e9b04ff3f37abb03b75401cb1861e521681fa` | MIT (`LICENSE`) | Its `scripts/tests` folder is left out |
| `skills/animation-principles` | [dylantarre/animation-principles](https://github.com/dylantarre/animation-principles) `skills/` | `83597134ba8ff59838270f94d7ac7282ffa3b54d` | MIT (`LICENSE`) | The 144 skills are kept unchanged as `references/<category>/<name>.md` behind one new index `SKILL.md`, so the plugin adds one skill instead of 144 |

`impeccable`'s `scripts/impeccable` launcher runs a separate compiled engine, which it finds installed or downloads
and checks against `scripts/engine-checksums.txt`. The weft skills use only `impeccable`'s reference playbooks on the
canvas and never call the engine there.

[superpowers](https://github.com/obra/superpowers) (MIT) is not bundled: its skills refer to each other as
`superpowers:…` and it installs its own session hook, so it is listed as a separate plugin in this repository's
marketplace (`/plugin install superpowers@weft`).

To update a bundled skill, copy the folder again from a newer commit and update the commit here.
