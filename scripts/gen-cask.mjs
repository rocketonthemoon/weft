// Generates a dual-arch (arm64 + x64) Homebrew cask (`weft.rb`) from a release version and SHA256SUMS.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const DEFAULT_REPO = "rocketonthemoon/weft";
const VERSION_RE = /^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$/;
const SHA256_RE = /^[0-9a-f]{64}$/i;
const REPO_RE = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;

/**
 * Parses a `sha256sum`-compatible SHA256SUMS text into a Map of basename -> lowercase sha256.
 */
export function parseSha256Sums(content) {
  const sums = new Map();
  for (const rawLine of String(content).split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || line.startsWith("#")) continue;
    const match = /^([0-9a-fA-F]{64})\s+\*?(.+)$/.exec(line);
    if (!match) throw new Error(`Invalid SHA256SUMS line: ${rawLine}`);
    const [, digest, rawName] = match;
    const name = path.posix.basename(rawName.trim().replace(/^\.\//, ""));
    sums.set(name, digest.toLowerCase());
  }
  return sums;
}

/**
 * Extracts the arm64 and x64 macOS `.dmg` SHA-256 digests for `version`.
 */
export function macDigestsForVersion(sums, version) {
  const arm64File = `weft_${version}_mac_arm64.dmg`;
  const x64File = `weft_${version}_mac_x64.dmg`;
  const arm64Sha = sums.get(arm64File);
  const x64Sha = sums.get(x64File);
  if (!arm64Sha) throw new Error(`SHA256SUMS is missing ${arm64File}`);
  if (!x64Sha) throw new Error(`SHA256SUMS is missing ${x64File}`);
  return { arm64File, x64File, arm64Sha, x64Sha };
}

/**
 * Renders a dual-arch Homebrew cask definition (`weft.rb`).
 */
export function renderCask({ version, arm64Sha, x64Sha, repo = DEFAULT_REPO }) {
  const cleanVersion = String(version ?? "").trim().replace(/^v/, "");
  if (!VERSION_RE.test(cleanVersion)) throw new Error(`Invalid version: ${version}`);
  if (!SHA256_RE.test(String(arm64Sha ?? ""))) throw new Error(`Invalid arm64 sha256: ${arm64Sha}`);
  if (!SHA256_RE.test(String(x64Sha ?? ""))) throw new Error(`Invalid x64 sha256: ${x64Sha}`);
  if (!REPO_RE.test(String(repo ?? ""))) throw new Error(`Invalid repository slug: ${repo}`);

  const arm = arm64Sha.toLowerCase();
  const intel = x64Sha.toLowerCase();

  return `cask "weft" do
  arch arm: "arm64", intel: "x64"

  version "${cleanVersion}"
  sha256 arm:   "${arm}",
         intel: "${intel}"

  url "https://github.com/${repo}/releases/download/v#{version}/weft_#{version}_mac_#{arch}.dmg"
  name "weft"
  desc "The agent design harness"
  homepage "https://weftdesign.vercel.app/"

  livecheck do
    url :url
    strategy :github_latest
  end

  app "weft.app"

  zap trash: [
    "~/Library/Application Support/weft",
    "~/Library/Logs/weft",
  ]
end
`;
}

/**
 * Generates a Homebrew cask string directly from a release version and SHA256SUMS text.
 */
export function generateCaskFromSums({ version, sumsContent, repo = DEFAULT_REPO }) {
  const cleanVersion = String(version ?? "").trim().replace(/^v/, "");
  if (!VERSION_RE.test(cleanVersion)) throw new Error(`Invalid version: ${version}`);
  const sums = parseSha256Sums(sumsContent);
  const { arm64Sha, x64Sha } = macDigestsForVersion(sums, cleanVersion);
  return renderCask({ version: cleanVersion, arm64Sha, x64Sha, repo });
}

function parseArgs(argv) {
  const opts = { repo: DEFAULT_REPO };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--version") opts.version = argv[++i];
    else if (arg === "--sums") opts.sums = argv[++i];
    else if (arg === "--out") opts.out = argv[++i];
    else if (arg === "--repo") opts.repo = argv[++i];
    else if (arg === "--help" || arg === "-h") opts.help = true;
    else throw new Error(`Unknown argument: ${arg}`);
  }
  return opts;
}

const isMain = process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isMain) {
  const opts = parseArgs(process.argv.slice(2));
  if (opts.help || !opts.version || !opts.sums) {
    console.error("Usage: node scripts/gen-cask.mjs --version <semver> --sums <SHA256SUMS> [--out <weft.rb>] [--repo <owner/repo>]");
    process.exit(opts.help ? 0 : 2);
  }
  const cask = generateCaskFromSums({
    version: opts.version,
    sumsContent: readFileSync(opts.sums, "utf8"),
    repo: opts.repo,
  });
  if (opts.out) {
    mkdirSync(path.dirname(path.resolve(opts.out)), { recursive: true });
    writeFileSync(opts.out, cask, "utf8");
  } else {
    process.stdout.write(cask);
  }
}
