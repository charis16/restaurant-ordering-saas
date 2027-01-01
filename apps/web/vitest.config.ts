import { fileURLToPath } from "node:url";

import { defineConfig } from "vitest/config";

/**
 * Component/unit tests for the guest payment experience (Phase P5). TSX is
 * transformed with the tsconfig's `react-jsx` runtime, so no extra React plugin
 * is needed; jsdom supplies the DOM.
 */
export default defineConfig({
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
    include: ["src/**/*.test.{ts,tsx}"],
  },
});
