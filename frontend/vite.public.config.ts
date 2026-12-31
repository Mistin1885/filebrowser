import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vite";

// Keep guest assets independent of the member app, including all lazy routes.
export default defineConfig({
  plugins: [vue()],
  publicDir: false,
  build: {
    outDir: "dist/guest",
    lib: {
      entry: "src/publicFile.ts",
      name: "PublicFile",
      formats: ["iife"],
      fileName: () => "viewer.js",
      cssFileName: "viewer",
    },
  },
});
