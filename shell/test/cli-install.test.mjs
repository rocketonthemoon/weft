import assert from "node:assert/strict";
import { chmodSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readlinkSync, rmSync, statSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import {
  buildLauncherScript,
  buildWindowsShims,
  getCliStatus,
  installCli,
  isDirOnPath,
  isWeftCliTarget,
  resolveLaunchFolder,
  uninstallCli,
  WEFT_LAUNCHER_MARKER,
  windowsPathGuidance,
} from "../src/cli-install.mjs";

function withTempDir(fn) {
  const dir = mkdtempSync(path.join(os.tmpdir(), "weft-cli-test-"));
  try {
    return fn(dir);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

test("resolveLaunchFolder handles packaged, unpackaged, flags, and invalid paths", () => {
  withTempDir((tmp) => {
    const proj = path.join(tmp, "my project");
    const file = path.join(tmp, "notes.txt");
    mkdirSync(proj);
    writeFileSync(file, "hello");

    // Packaged: argv[1] is candidate
    assert.equal(resolveLaunchFolder(["/Applications/weft.app/Contents/MacOS/weft", proj]), proj);
    assert.equal(resolveLaunchFolder(["weft", "--no-sandbox", "--user-data-dir=/tmp/x", "my project"], { cwd: tmp }), proj);
    assert.equal(resolveLaunchFolder(["weft", "--", proj]), proj);
    assert.equal(resolveLaunchFolder(["weft", file]), "");
    assert.equal(resolveLaunchFolder(["weft", path.join(tmp, "missing")]), "");
    assert.equal(resolveLaunchFolder(["weft"]), "");

    // From the repository weft's own folder is an argument too, with flags on either side of it.
    assert.equal(resolveLaunchFolder(["electron", "."], { cwd: tmp, appPath: tmp }), "");
    assert.equal(resolveLaunchFolder(["electron", "--inspect=0", "--no-sandbox", tmp], { appPath: tmp }), "");
    assert.equal(resolveLaunchFolder(["electron", "--no-sandbox", ".", "my project"], { cwd: tmp, appPath: tmp }), proj);
    assert.equal(resolveLaunchFolder(["electron", tmp, "--no-sandbox", proj], { appPath: tmp }), proj);
  });
});

test("isDirOnPath normalizes slashes and case on Windows", () => {
  assert.equal(isDirOnPath("/home/u/.local/bin", "/usr/bin:/home/u/.local/bin/", "linux"), true);
  assert.equal(isDirOnPath("/home/u/.local/bin", "/usr/bin:/opt/bin", "linux"), false);
  assert.equal(isDirOnPath("C:\\Users\\A\\AppData\\Local\\weft\\bin", "C:\\Windows;c:\\users\\a\\appdata\\local\\weft\\bin\\", "win32"), true);
  assert.equal(isDirOnPath("", "/usr/bin", "linux"), false);
});

test("buildLauncherScript safely quotes executable paths with spaces and single quotes", () => {
  const exe = "/Applications/weft's app/Contents/MacOS/weft";
  const macScript = buildLauncherScript({ executable: exe, platform: "darwin" });
  assert.ok(macScript.startsWith("#!/bin/sh\n" + WEFT_LAUNCHER_MARKER));
  assert.ok(macScript.includes("WEFT_EXECUTABLE='/Applications/weft'\\''s app/Contents/MacOS/weft'"));
  assert.ok(macScript.includes('exec "$WEFT_EXECUTABLE" "$@"'));

  const linuxScript = buildLauncherScript({ executable: "/opt/weft.AppImage", platform: "linux" });
  assert.ok(linuxScript.includes('nohup "$WEFT_EXECUTABLE" "$@" >/dev/null 2>&1 &'));
});

// Windows has a colon in each path and no right to execute, so there a Mac's PATH and a file's mode can't be tried.
const posix = process.platform !== "win32";

test("macOS installCli creates symlink, falls back when primary dir is unwritable, and uninstalls safely", () => {
  withTempDir((tmp) => {
    const home = path.join(tmp, "home");
    const primaryDir = path.join(tmp, "primary-bin");
    const primary = path.join(primaryDir, "weft");
    const fallback = path.join(home, ".local", "bin", "weft");
    const scriptDir = path.join(tmp, "app-support", "bin");
    const fakeExe = path.join(tmp, "weft.app", "Contents", "MacOS", "weft");
    mkdirSync(path.dirname(fakeExe), { recursive: true });
    writeFileSync(fakeExe, "#!/bin/sh\n");
    mkdirSync(primaryDir, { recursive: true });

    // Primary writable path
    const res = installCli({
      platform: "darwin",
      home,
      executable: fakeExe,
      primaryTarget: primary,
      fallbackTarget: fallback,
      scriptDir,
      pathEnv: primaryDir,
    });
    assert.equal(res.installed, true);
    assert.equal(res.usedFallback, false);
    if (posix) assert.equal(res.onPath, true);
    assert.equal(lstatSync(primary).isSymbolicLink(), true);
    assert.equal(readlinkSync(primary), path.join(scriptDir, "weft"));
    assert.equal(getCliStatus({ platform: "darwin", home, executable: fakeExe, primaryTarget: primary, fallbackTarget: fallback, scriptDir, pathEnv: primaryDir }).installed, true);

    // Uninstall removes weft symlink and managed script
    const rmRes = uninstallCli({ platform: "darwin", home, executable: fakeExe, primaryTarget: primary, fallbackTarget: fallback, scriptDir });
    assert.equal(rmRes.removed, true);
    assert.equal(existsSync(primary), false);
    assert.equal(existsSync(path.join(scriptDir, "weft")), false);

    // Fallback when primary dir is read-only (skip when running as root)
    if (typeof process.getuid === "function" && process.getuid() !== 0) {
      chmodSync(primaryDir, 0o555);
      try {
        const fbRes = installCli({
          platform: "darwin",
          home,
          executable: fakeExe,
          primaryTarget: primary,
          fallbackTarget: fallback,
          scriptDir,
          pathEnv: "/usr/bin:/bin",
        });
        assert.equal(fbRes.installed, true);
        assert.equal(fbRes.usedFallback, true);
        assert.equal(fbRes.path, fallback);
        assert.equal(fbRes.onPath, false);
        assert.match(fbRes.message, /PATH/);
        assert.equal(lstatSync(fallback).isSymbolicLink(), true);
        const rmFb = uninstallCli({ platform: "darwin", home, executable: fakeExe, primaryTarget: primary, fallbackTarget: fallback, scriptDir });
        assert.equal(rmFb.removed, true);
        assert.equal(existsSync(fallback), false);
      } finally {
        chmodSync(primaryDir, 0o755);
      }
    }
  });
});

test("installCli and uninstallCli refuse to clobber foreign binaries", () => {
  withTempDir((tmp) => {
    const target = path.join(tmp, "bin", "weft");
    mkdirSync(path.dirname(target), { recursive: true });
    writeFileSync(target, "#!/bin/sh\necho somebody-else\n", { mode: 0o755 });

    assert.equal(isWeftCliTarget(target, { platform: "linux" }), false);
    assert.throws(() => installCli({ platform: "linux", executable: "/opt/weft", primaryTarget: target }), /already exists/);

    const rmRes = uninstallCli({ platform: "linux", executable: "/opt/weft", primaryTarget: target });
    assert.equal(rmRes.removed, false);
    assert.deepEqual(rmRes.skipped, [target]);
    assert.equal(existsSync(target), true);

    const replaced = installCli({ platform: "linux", executable: "/opt/weft", primaryTarget: target, replace: true });
    assert.equal(replaced.installed, true);
    assert.equal(isWeftCliTarget(target, { platform: "linux" }), true);
  });
});

test("Linux installCli writes executable wrapper in ~/.local/bin/weft", () => {
  withTempDir((tmp) => {
    const home = path.join(tmp, "home");
    const fakeAppImage = path.join(tmp, "weft_0.6.1_linux_x86_64.AppImage");
    writeFileSync(fakeAppImage, "");

    const res = installCli({
      platform: "linux",
      home,
      executable: fakeAppImage,
      pathEnv: "/usr/bin",
    });
    const expected = path.join(home, ".local", "bin", "weft");
    assert.equal(res.installed, true);
    assert.equal(res.path, expected);
    assert.equal(res.onPath, false);
    assert.match(res.message, /PATH/);
    if (posix) assert.equal((statSync(expected).mode & 0o111) !== 0, true);
    assert.ok(readFileSync(expected, "utf8").includes(fakeAppImage));

    const status = getCliStatus({ platform: "linux", home, executable: fakeAppImage, pathEnv: path.dirname(expected) });
    assert.equal(status.installed, true);
    if (posix) assert.equal(status.onPath, true);

    const rmRes = uninstallCli({ platform: "linux", home, executable: fakeAppImage });
    assert.equal(rmRes.removed, true);
    assert.equal(existsSync(expected), false);
  });
});

test("Windows installCli writes .cmd/.ps1 shims and returns PowerShell PATH guidance", () => {
  withTempDir((tmp) => {
    const home = path.join(tmp, "home");
    const localAppData = path.join(tmp, "LocalAppData");
    const exe = "C:\\Users\\Alice\\AppData\\Local\\Programs\\weft\\weft.exe";

    const shims = buildWindowsShims({ executable: exe });
    assert.ok(shims.cmd.includes("rem weft-cli-launcher"));
    assert.ok(shims.ps1.includes(WEFT_LAUNCHER_MARKER));
    assert.match(windowsPathGuidance("C:\\weft\\bin"), /SetEnvironmentVariable/);

    const res = installCli({
      platform: "win32",
      home,
      env: { LOCALAPPDATA: localAppData, PATH: "C:\\Windows" },
      executable: exe,
    });
    const expectedCmd = path.join(localAppData, "weft", "bin", "weft.cmd");
    const expectedPs1 = path.join(localAppData, "weft", "bin", "weft.ps1");
    assert.equal(res.installed, true);
    assert.equal(res.path, expectedCmd);
    assert.equal(res.ps1Path, expectedPs1);
    assert.equal(res.onPath, false);
    assert.match(res.message, /PowerShell/);
    assert.ok(existsSync(expectedCmd));
    assert.ok(existsSync(expectedPs1));

    assert.equal(getCliStatus({ platform: "win32", home, env: { LOCALAPPDATA: localAppData }, executable: exe }).installed, true);
    const rmRes = uninstallCli({ platform: "win32", home, env: { LOCALAPPDATA: localAppData }, executable: exe });
    assert.equal(rmRes.removed, true);
    assert.equal(existsSync(expectedCmd), false);
    assert.equal(existsSync(expectedPs1), false);
  });
});
