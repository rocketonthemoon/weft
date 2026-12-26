// The interface of the desktop app: ui/ is the source, `npm run build` writes the files that weft-core serves to public/.
import { appendFileSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

const here = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig({
  root: here,
  plugins: [svelte(), {
    // A font that only the CSS names is not in the list that the build writes by itself.
    name: "license-of-inter",
    writeBundle: { order: "post", handler: () => {
      const of = path.join(here, "..", "node_modules", "inter-ui");
      const { version, license } = JSON.parse(readFileSync(path.join(of, "package.json"), "utf8")) as { version: string; license: string };
      appendFileSync(path.join(here, "..", "public", "licenses.md"), `\n## inter-ui - ${version} (${license})\n\n${readFileSync(path.join(of, "LICENSE.txt"), "utf8")}`);
    } },
  }],
  build: {
    outDir: path.join(here, "..", "public"),
    emptyOutDir: true,
    license: { fileName: "licenses.md" }, // of the packages in the interface; it goes into the installers
    cssMinify: false, // leave the CSS as written
    rolldownOptions: {
      input: { live: path.join(here, "live.html") },
      output: {
        manualChunks(id) {
          // Only split third-party packages so app chunks do not form circular ES module init cycles.
          if (id.includes("node_modules")) return /monaco-editor|dompurify/.test(id) ? undefined : "vendor"; // the code editor loads by itself, when a file opens
        },
      },
    },
  },
});
