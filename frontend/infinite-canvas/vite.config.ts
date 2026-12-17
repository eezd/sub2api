import { defineConfig } from "vite";
import { readFileSync } from "node:fs";
const licenses = ["LICENSE", "THIRD_PARTY_NOTICES.md"]
  .map((name) => readFileSync(new URL(name, import.meta.url), "utf8"))
  .join("\n\n");
export default defineConfig({
  esbuild: { legalComments: "inline" },
  define: { "process.env.NODE_ENV": JSON.stringify("production") },
  build: {
    lib: {
      entry: "src/index.tsx",
      formats: ["es"],
      fileName: () => "index.js",
    },
    rollupOptions: {
      output: { inlineDynamicImports: true, banner: `/*!\n${licenses}\n*/` },
    },
    minify: true,
  },
});
