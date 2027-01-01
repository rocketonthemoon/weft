import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { generateCaskFromSums, macDigestsForVersion, parseSha256Sums, renderCask } from "../../scripts/gen-cask.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const scriptPath = path.resolve(here, "../../scripts/gen-cask.mjs");
const ARM_SHA = "a".repeat(64);
const X64_SHA = "b".repeat(64);
const DEB_SHA = "c".repeat(64);

const SAMPLE_SUMS = [
  `${ARM_SHA}  weft_0.6.1_mac_arm64.dmg`,
  `${X64_SHA} *./weft_0.6.1_mac_x64.dmg`,
  `${DEB_SHA}  weft_0.6.1_linux_amd64.deb`,
  "",
].join("\n");

test("parseSha256Sums supports standard, binary, and ./ prefixes", () => {
  const sums = parseSha256Sums(SAMPLE_SUMS);
  assert.equal(sums.get("weft_0.6.1_mac_arm64.dmg"), ARM_SHA);
  assert.equal(sums.get("weft_0.6.1_mac_x64.dmg"), X64_SHA);
  assert.equal(sums.get("weft_0.6.1_linux_amd64.deb"), DEB_SHA);
  assert.throws(() => parseSha256Sums("not-a-hash  file.dmg"), /Invalid SHA256SUMS line/);
});

test("macDigestsForVersion extracts exact arm64 and x64 dmg digests and rejects missing entries", () => {
  const sums = parseSha256Sums(SAMPLE_SUMS);
  assert.deepEqual(macDigestsForVersion(sums, "0.6.1"), {
    arm64File: "weft_0.6.1_mac_arm64.dmg",
    x64File: "weft_0.6.1_mac_x64.dmg",
    arm64Sha: ARM_SHA,
    x64Sha: X64_SHA,
  });
  assert.throws(() => macDigestsForVersion(sums, "0.6.2"), /missing weft_0\.6\.2_mac_arm64\.dmg/);
  assert.throws(
    () => macDigestsForVersion(parseSha256Sums(`${ARM_SHA}  weft_0.6.1_mac_arm64.dmg`), "0.6.1"),
    /missing weft_0\.6\.1_mac_x64\.dmg/,
  );
});

test("renderCask emits valid dual-arch Homebrew cask and rejects bad input", () => {
  const rb = renderCask({ version: "v0.6.1", arm64Sha: ARM_SHA.toUpperCase(), x64Sha: X64_SHA });
  assert.ok(rb.includes('cask "weft" do'));
  assert.ok(rb.includes('arch arm: "arm64", intel: "x64"'));
  assert.ok(rb.includes('version "0.6.1"'));
  assert.ok(rb.includes(`sha256 arm:   "${ARM_SHA}",`));
  assert.ok(rb.includes(`intel: "${X64_SHA}"`));
  assert.ok(rb.includes('url "https://github.com/rocketonthemoon/weft/releases/download/v#{version}/weft_#{version}_mac_#{arch}.dmg"'));
  assert.ok(rb.includes('app "weft.app"'));

  assert.throws(() => renderCask({ version: '0.6.1"\nend', arm64Sha: ARM_SHA, x64Sha: X64_SHA }), /Invalid version/);
  assert.throws(() => renderCask({ version: "0.6.1", arm64Sha: "bad", x64Sha: X64_SHA }), /Invalid arm64 sha256/);
  assert.throws(() => renderCask({ version: "0.6.1", arm64Sha: ARM_SHA, x64Sha: "bad" }), /Invalid x64 sha256/);
  assert.throws(() => renderCask({ version: "0.6.1", arm64Sha: ARM_SHA, x64Sha: X64_SHA, repo: "bad repo" }), /Invalid repository/);
});

test("generateCaskFromSums CLI writes weft.rb from SHA256SUMS", () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), "weft-cask-test-"));
  try {
    const sumsPath = path.join(dir, "SHA256SUMS");
    const outPath = path.join(dir, "weft.rb");
    writeFileSync(sumsPath, SAMPLE_SUMS);
    execFileSync(process.execPath, [scriptPath, "--version", "0.6.1", "--sums", sumsPath, "--out", outPath]);
    const actual = readFileSync(outPath, "utf8");
    const expected = generateCaskFromSums({ version: "0.6.1", sumsContent: SAMPLE_SUMS });
    assert.equal(actual, expected);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
