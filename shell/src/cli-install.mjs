// Cross-platform installer/uninstaller and launch-argument resolver for the `weft` CLI.
import { chmodSync, existsSync, lstatSync, mkdirSync, readFileSync, readlinkSync, realpathSync, renameSync, rmSync, statSync, symlinkSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

export const WEFT_LAUNCHER_MARKER = "# weft-cli-launcher";

const quoteSh = (text) => `'${String(text).replaceAll("'", "'\\''")}'`;
const quoteCmd = (text) => String(text).replaceAll('"', '""');
const quotePs = (text) => `'${String(text).replaceAll("'", "''")}'`;

/**
 * Resolves a project directory passed on the command line (launch or second-instance).
 * From the repository (`electron [flags] . [dir]`) weft's own folder is an argument too; `appPath` says which, and it is no project.
 * Returns the resolved directory path, or "" if none is present or valid.
 */
export function resolveLaunchFolder(argv, { cwd = process.cwd(), appPath = "", statFn = statSync } = {}) {
  if (!Array.isArray(argv)) return "";
  const args = argv.slice(1);
  let afterSeparator = false;
  for (const raw of args) {
    if (typeof raw !== "string" || !raw) continue;
    if (!afterSeparator) {
      if (raw === "--") { afterSeparator = true; continue; }
      if (raw.startsWith("-")) continue;
    }
    const candidate = path.resolve(cwd, raw);
    if (appPath && candidate === path.resolve(appPath)) continue;
    try {
      if (statFn(candidate).isDirectory()) return candidate;
    } catch {
      // Ignore missing or unreadable paths.
    }
  }
  return "";
}

/** Whether `dir` appears on the given PATH string. */
export function isDirOnPath(dir, pathEnv = process.env.PATH ?? "", platform = process.platform) {
  if (!dir || !pathEnv) return false;
  const sep = platform === "win32" ? ";" : ":";
  const normalize = (p) => {
    const clean = p.trim().replace(/^"|"$/g, "").replace(/[\\/]+$/, "");
    return platform === "win32" ? clean.toLowerCase() : clean;
  };
  const target = normalize(dir);
  return pathEnv.split(sep).some((entry) => normalize(entry) === target);
}

/** Builds a POSIX launcher script that passes an optional resolved folder to weft. */
export function buildLauncherScript({ executable, platform = process.platform }) {
  const execLine = platform === "darwin"
    ? 'exec "$WEFT_EXECUTABLE" "$@"'
    : 'nohup "$WEFT_EXECUTABLE" "$@" >/dev/null 2>&1 &';
  return [
    "#!/bin/sh",
    WEFT_LAUNCHER_MARKER,
    `WEFT_EXECUTABLE=${quoteSh(executable)}`,
    'if [ ! -e "$WEFT_EXECUTABLE" ]; then',
    '  echo "weft executable not found: $WEFT_EXECUTABLE" >&2',
    "  exit 1",
    "fi",
    'if [ "$#" -gt 0 ] && [ "$1" != "--" ] && [ "${1#-}" = "$1" ] && [ -d "$1" ]; then',
    '  target="$(CDPATH= cd -- "$1" && pwd)"',
    "  shift",
    '  set -- "$target" "$@"',
    "fi",
    execLine,
    "",
  ].join("\n");
}

/** Builds Windows `.cmd` and `.ps1` shims for opening folders in weft from cmd.exe or PowerShell. */
export function buildWindowsShims({ executable }) {
  const cmd = [
    "@echo off",
    "rem weft-cli-launcher",
    `set "WEFT_EXE=${quoteCmd(executable)}"`,
    'if not exist "%WEFT_EXE%" (',
    '  echo weft executable not found: %WEFT_EXE% 1>&2',
    "  exit /b 1",
    ")",
    'start "" "%WEFT_EXE%" %*',
    "",
  ].join("\r\n");

  const ps1 = [
    WEFT_LAUNCHER_MARKER,
    `$WeftExe = ${quotePs(executable)}`,
    'if (-not (Test-Path -LiteralPath $WeftExe)) { throw "weft executable not found: $WeftExe" }',
    "if ($args.Count -gt 0 -and -not $args[0].StartsWith('-') -and (Test-Path -LiteralPath $args[0] -PathType Container)) {",
    "  $resolved = (Resolve-Path -LiteralPath $args[0]).Path",
    "  $rest = if ($args.Count -gt 1) { $args[1..($args.Count - 1)] } else { @() }",
    "  Start-Process -FilePath $WeftExe -ArgumentList (@($resolved) + $rest) | Out-Null",
    "} else {",
    "  Start-Process -FilePath $WeftExe -ArgumentList $args | Out-Null",
    "}",
    "",
  ].join("\r\n");

  return { cmd, ps1 };
}

/** PowerShell command snippet for adding `binDir` to the current user's PATH. */
export function windowsPathGuidance(binDir) {
  const escaped = quotePs(binDir);
  return [
    `To add weft to your PATH, run in PowerShell:`,
    `[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";${binDir}", "User")`,
    `Or for the current session only: $env:Path += ";${binDir}"`,
    `(Shims written to ${escaped})`,
  ].join("\n");
}

function defaultDirs({ platform, home, env }) {
  if (platform === "darwin") {
    return {
      primary: "/usr/local/bin/weft",
      fallback: path.join(home, ".local", "bin", "weft"),
      scriptDir: path.join(home, "Library", "Application Support", "weft", "bin"),
    };
  }
  if (platform === "win32") {
    const localAppData = env?.LOCALAPPDATA || path.join(home, "AppData", "Local");
    const binDir = path.join(localAppData, "weft", "bin");
    return {
      primary: path.join(binDir, "weft.cmd"),
      ps1: path.join(binDir, "weft.ps1"),
      binDir,
    };
  }
  return {
    primary: path.join(home, ".local", "bin", "weft"),
  };
}

/**
 * Checks whether an existing path belongs to weft's CLI installer.
 * Returns `null` when nothing exists at `target`, `true` if owned by weft, `false` otherwise.
 */
export function isWeftCliTarget(target, { scriptPath, executable, platform = process.platform } = {}) {
  let info;
  try {
    info = lstatSync(target);
  } catch (err) {
    if (err?.code === "ENOENT") return null;
    return false;
  }
  if (info.isSymbolicLink()) {
    let raw = "";
    try { raw = readlinkSync(target); } catch { return false; }
    if (raw.includes("/weft.app/Contents/") || raw.includes("/weft/bin/weft")) return true;
    const candidates = [scriptPath, executable].filter(Boolean);
    for (const c of candidates) {
      try {
        if (realpathSync(target) === realpathSync(c)) return true;
      } catch {
        if (path.resolve(path.dirname(target), raw) === path.resolve(c)) return true;
      }
    }
    return false;
  }
  if (!info.isFile()) return false;
  try {
    const text = readFileSync(target, "utf8");
    if (platform === "win32") return text.includes("rem weft-cli-launcher") || text.includes(WEFT_LAUNCHER_MARKER);
    return text.startsWith("#!/bin/sh\n" + WEFT_LAUNCHER_MARKER);
  } catch {
    return false;
  }
}

function writeFileAtomic(target, content, mode) {
  mkdirSync(path.dirname(target), { recursive: true });
  const tmp = `${target}.${process.pid}.${Date.now()}.tmp`;
  try {
    writeFileSync(tmp, content, { mode });
    if (mode !== undefined && process.platform !== "win32") chmodSync(tmp, mode);
    renameSync(tmp, target);
  } catch (err) {
    try { rmSync(tmp, { force: true }); } catch { /* ignore cleanup failure */ }
    throw err;
  }
}

function isPermissionError(err) {
  return err?.code === "EACCES" || err?.code === "EPERM" || err?.code === "EROFS";
}

function pathHintFor(dir, pathEnv, platform) {
  if (isDirOnPath(dir, pathEnv, platform)) return "";
  if (platform === "win32") return windowsPathGuidance(dir);
  return `${dir} is not on your PATH yet. Add this to your shell profile:\nexport PATH="${dir}:$PATH"`;
}

/**
 * Inspects whether the `weft` CLI command is currently installed.
 */
export function getCliStatus({
  platform = process.platform,
  home = os.homedir(),
  env = process.env,
  executable = process.env.APPIMAGE || process.execPath,
  primaryTarget,
  fallbackTarget,
  scriptDir,
  pathEnv = env?.PATH ?? "",
} = {}) {
  const defaults = defaultDirs({ platform, home, env });
  const primary = primaryTarget || defaults.primary;
  const fallback = platform === "darwin" ? (fallbackTarget || defaults.fallback) : undefined;
  const managedScript = platform === "darwin" ? path.join(scriptDir || defaults.scriptDir, "weft") : undefined;

  if (isWeftCliTarget(primary, { scriptPath: managedScript, executable, platform }) === true) {
    return { installed: true, path: primary, onPath: isDirOnPath(path.dirname(primary), pathEnv, platform), platform };
  }
  if (fallback && isWeftCliTarget(fallback, { scriptPath: managedScript, executable, platform }) === true) {
    return { installed: true, path: fallback, onPath: isDirOnPath(path.dirname(fallback), pathEnv, platform), platform };
  }
  return { installed: false, path: primary, fallbackPath: fallback, onPath: isDirOnPath(path.dirname(primary), pathEnv, platform), platform };
}

/**
 * Installs the `weft` CLI command for the current platform:
 * - macOS: writes launcher script and symlinks `/usr/local/bin/weft` (falling back to `~/.local/bin/weft`).
 * - Linux: writes executable POSIX wrapper script to `~/.local/bin/weft`.
 * - Windows: writes `weft.cmd` and `weft.ps1` shims in `%LOCALAPPDATA%\weft\bin` with PowerShell PATH guidance.
 */
export function installCli({
  platform = process.platform,
  home = os.homedir(),
  env = process.env,
  executable = process.env.APPIMAGE || process.execPath,
  primaryTarget,
  fallbackTarget,
  scriptDir,
  replace = false,
  pathEnv = env?.PATH ?? "",
} = {}) {
  if (!executable) throw new Error("Missing weft executable path.");
  const defaults = defaultDirs({ platform, home, env });

  if (platform === "win32") {
    const cmdPath = primaryTarget || defaults.primary;
    const binDir = path.dirname(cmdPath);
    const ps1Path = defaults.ps1 || path.join(binDir, "weft.ps1");
    const owned = isWeftCliTarget(cmdPath, { executable, platform });
    if (owned === false && !replace) {
      throw new Error(`Another command already exists at ${cmdPath}. Pass replace: true to overwrite it.`);
    }
    const { cmd, ps1 } = buildWindowsShims({ executable });
    writeFileAtomic(cmdPath, cmd);
    writeFileAtomic(ps1Path, ps1);
    const onPath = isDirOnPath(binDir, pathEnv, platform);
    return {
      installed: true,
      path: cmdPath,
      ps1Path,
      usedFallback: false,
      onPath,
      message: onPath
        ? `Installed weft CLI shims at ${binDir}. Run \`weft .\` to open a project.`
        : `Installed weft CLI shims at ${binDir}.\n${windowsPathGuidance(binDir)}`,
    };
  }

  if (platform === "darwin") {
    const primary = primaryTarget || defaults.primary;
    const fallback = fallbackTarget || defaults.fallback;
    const managedScript = path.join(scriptDir || defaults.scriptDir, "weft");
    writeFileAtomic(managedScript, buildLauncherScript({ executable, platform }), 0o755);

    const trySymlink = (target) => {
      const owned = isWeftCliTarget(target, { scriptPath: managedScript, executable, platform });
      if (owned === false && !replace) {
        const err = new Error(`Another command already exists at ${target}.`);
        err.code = "EWEFT_FOREIGN";
        throw err;
      }
      mkdirSync(path.dirname(target), { recursive: true });
      if (existsSync(target) || owned !== null) rmSync(target, { force: true });
      symlinkSync(managedScript, target);
    };

    try {
      trySymlink(primary);
      const hint = pathHintFor(path.dirname(primary), pathEnv, platform);
      return {
        installed: true,
        path: primary,
        scriptPath: managedScript,
        usedFallback: false,
        onPath: !hint,
        message: hint
          ? `Installed weft command at ${primary}.\n${hint}`
          : `Installed weft command at ${primary}. Run \`weft .\` to open a project.`,
      };
    } catch (err) {
      if (err?.code === "EWEFT_FOREIGN" || !isPermissionError(err) || !fallback || fallback === primary) throw err;
      trySymlink(fallback);
      const hint = pathHintFor(path.dirname(fallback), pathEnv, platform);
      return {
        installed: true,
        path: fallback,
        scriptPath: managedScript,
        usedFallback: true,
        onPath: !hint,
        message: [
          `Could not write to ${primary} (${err.code}); installed fallback symlink at ${fallback}.`,
          hint,
        ].filter(Boolean).join("\n"),
      };
    }
  }

  // Linux (and other POSIX platforms)
  const target = primaryTarget || defaults.primary;
  const owned = isWeftCliTarget(target, { executable, platform });
  if (owned === false && !replace) {
    throw new Error(`Another command already exists at ${target}. Pass replace: true to overwrite it.`);
  }
  writeFileAtomic(target, buildLauncherScript({ executable, platform }), 0o755);
  const hint = pathHintFor(path.dirname(target), pathEnv, platform);
  return {
    installed: true,
    path: target,
    usedFallback: false,
    onPath: !hint,
    message: hint
      ? `Installed weft command at ${target}.\n${hint}`
      : `Installed weft command at ${target}. Run \`weft .\` to open a project.`,
  };
}

/**
 * Removes weft's CLI command (never touching an unrelated binary at the same path).
 */
export function uninstallCli({
  platform = process.platform,
  home = os.homedir(),
  env = process.env,
  executable = process.env.APPIMAGE || process.execPath,
  primaryTarget,
  fallbackTarget,
  scriptDir,
} = {}) {
  const defaults = defaultDirs({ platform, home, env });
  const targets = platform === "darwin"
    ? [primaryTarget || defaults.primary, fallbackTarget || defaults.fallback]
    : [primaryTarget || defaults.primary];
  const managedScript = platform === "darwin" ? path.join(scriptDir || defaults.scriptDir, "weft") : undefined;

  const removed = [];
  const skipped = [];

  for (const target of targets) {
    const owned = isWeftCliTarget(target, { scriptPath: managedScript, executable, platform });
    if (owned === null) continue;
    if (owned === false) {
      skipped.push(target);
      continue;
    }
    rmSync(target, { force: true });
    removed.push(target);
  }

  if (platform === "win32") {
    const ps1Path = defaults.ps1 || path.join(path.dirname(targets[0]), "weft.ps1");
    if (isWeftCliTarget(ps1Path, { executable, platform }) === true) {
      rmSync(ps1Path, { force: true });
      removed.push(ps1Path);
    }
  }

  if (managedScript && isWeftCliTarget(managedScript, { executable, platform }) === true) {
    rmSync(managedScript, { force: true });
  }

  if (removed.length > 0) {
    return { removed: true, paths: removed, skipped, message: `Removed weft command (${removed.join(", ")}).` };
  }
  if (skipped.length > 0) {
    return { removed: false, paths: [], skipped, message: `Left non-weft command untouched at ${skipped.join(", ")}.` };
  }
  return { removed: false, paths: [], skipped: [], message: "The weft command was not installed." };
}
