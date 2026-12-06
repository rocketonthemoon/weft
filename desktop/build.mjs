// Builds the native Wails v2 desktop binary from desktop/.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const desktopDir = path.dirname(fileURLToPath(import.meta.url));

function resolveWails() {
  try {
    const goBin = path.join(execFileSync("go", ["env", "GOPATH"], { encoding: "utf8" }).trim(), "bin");
    const ext = process.platform === "win32" ? ".exe" : "";
    const candidate = path.join(goBin, `wails${ext}`);
    if (fs.existsSync(candidate)) return candidate;
  } catch {
    // Fall back to PATH lookup below.
  }
  return "wails";
}

function extraTags() {
  if (process.platform !== "linux") return [];
  try {
    execFileSync("pkg-config", ["--exists", "webkit2gtk-4.0"], { stdio: "ignore" });
    return [];
  } catch {
    try {
      execFileSync("pkg-config", ["--exists", "webkit2gtk-4.1"], { stdio: "ignore" });
      return ["-tags", "webkit2_41"];
    } catch {
      return [];
    }
  }
}

function buildEnv() {
  const env = { ...process.env };
  // Outer `npm run` exports `npm_config_allow_scripts`, which npm v12 rejects in nested `npm ci`.
  for (const key of Object.keys(env)) {
    if (key.toLowerCase() === "npm_config_allow_scripts") {
      delete env[key];
    } else if (process.platform === "win32" && (key.toLowerCase() === "temp" || key.toLowerCase() === "tmp") && env[key]) {
      // Expand Windows 8.3 short paths (e.g. VARTOT~1) so tools and Defender exclusions match the canonical path.
      try {
        env[key] = fs.realpathSync.native(env[key]);
      } catch {
        // Keep original value if path cannot be resolved.
      }
    }
  }
  return env;
}

const wails = resolveWails();
execFileSync(wails, ["build", ...extraTags()], { cwd: desktopDir, env: buildEnv(), stdio: "inherit" });
