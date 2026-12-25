// Builds weft-core. Without an argument for this computer, next to the shell, for running from the repository; with
// "arm64" or "x64" for an installer.
import { execFileSync } from "node:child_process";
import { readFileSync, readdirSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const arch = process.argv[2] ?? "";
if (!["", "arm64", "x64"].includes(arch)) throw new Error(`weft has no build for ${arch}`);
const out = path.join(here, "bin", arch, `weft-core${process.platform === "win32" ? ".exe" : ""}`);
// Without C libraries, so that it runs on every version of the system.
const env = arch ? { ...process.env, CGO_ENABLED: "0", GOARCH: arch === "x64" ? "amd64" : arch } : process.env;
const { version } = JSON.parse(readFileSync(path.join(here, "package.json"), "utf8"));
execFileSync("go", ["build", "-trimpath", `-ldflags=${arch ? "-s -w " : ""}-X github.com/rocketonthemoon/weft/internal/agent.version=${version}`, "-o", out, "./cmd/weft-core"], { cwd: path.join(here, ".."), stdio: "inherit", env });

if (arch) {
  // The licences of what is in the program. The interface has its own list: public/licenses.md.
  const root = path.join(here, "..");
  const list = execFileSync("go", ["list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/weft-core"], { cwd: root, encoding: "utf8", env });
  const goroot = execFileSync("go", ["env", "GOROOT"], { cwd: root, encoding: "utf8" }).trim();
  const parts = [...new Set(list.split(/\r?\n/).filter(Boolean)), `Go\t${goroot}`];
  const texts = parts.map((p) => {
    const [name, dir] = p.split("\t");
    const files = readdirSync(dir).filter((f) => /^(licen[cs]e|copying|notice)/i.test(f));
    if (!files.length) throw new Error(`${name} has no licence file`);
    return `## ${name}\n\n${files.map((f) => readFileSync(path.join(dir, f), "utf8").trim()).join("\n\n")}\n`;
  });
  writeFileSync(path.join(path.dirname(out), "LICENSES-core.md"), `# Licences of the software in weft-core\n\n${texts.join("\n")}`);
}
