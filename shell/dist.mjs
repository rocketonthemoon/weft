// Makes the installer for this system, in dist/. On a Mac one for each kind of processor. Needs the built interface.
import { execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
if (!existsSync(path.join(here, "..", "public", "live.html"))) throw new Error("Build the interface first: npm run build in the folder above.");
const node = (...args) => execFileSync(process.execPath, args, { cwd: here, stdio: "inherit" });
const archs = process.platform === "darwin" ? ["arm64", "x64"] : [process.arch];
for (const arch of archs) node("build-core.mjs", arch);
node(path.join("node_modules", "electron-builder", "cli.js"), ...archs.map((a) => `--${a}`), "--publish", "never");
