// Builds weft-core next to the shell, for running from the repository.
import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const out = path.join(here, "bin", `weft-core${process.platform === "win32" ? ".exe" : ""}`);
execFileSync("go", ["build", "-trimpath", "-o", out, "./cmd/weft-core"], { cwd: path.join(here, ".."), stdio: "inherit" });
