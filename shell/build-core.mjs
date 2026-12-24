// Builds weft-core. Without an argument for this computer, next to the shell, for running from the repository; with
// "arm64" or "x64" for an installer.
import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const arch = process.argv[2] ?? "";
if (!["", "arm64", "x64"].includes(arch)) throw new Error(`weft has no build for ${arch}`);
const out = path.join(here, "bin", arch, `weft-core${process.platform === "win32" ? ".exe" : ""}`);
// Without C libraries, so that it runs on every version of the system.
const env = arch ? { ...process.env, CGO_ENABLED: "0", GOARCH: arch === "x64" ? "amd64" : arch } : process.env;
execFileSync("go", ["build", "-trimpath", ...(arch ? ["-ldflags=-s -w"] : []), "-o", out, "./cmd/weft-core"], { cwd: path.join(here, ".."), stdio: "inherit", env });
