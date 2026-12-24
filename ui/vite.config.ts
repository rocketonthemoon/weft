// The interface of the desktop app: ui/ is the source, `npm run build` writes the files that weft-core serves to public/.
import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

const here = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig({
  root: here,
  plugins: [svelte()],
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
