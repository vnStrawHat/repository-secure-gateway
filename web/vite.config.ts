import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// The API runs separately in development; RSG_API points at it.
const api = process.env.RSG_API || "http://127.0.0.1:8080";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    // Host is kept as is so the API's same-origin check sees Origin == Host.
    proxy: { "^/api/": api, "^/repo/": api },
  },
  build: {
    outDir: "dist",
    assetsDir: "assets",
    // Fonts stay files under /assets/, never data: URIs.
    assetsInlineLimit: 0,
  },
});
