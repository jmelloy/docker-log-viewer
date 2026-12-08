import { defineConfig, mergeConfig } from "vitest/config";
import viteConfig from "./vite.config";

// Component tests (Vue SFCs) run under Vitest + happy-dom. Plain utility tests
// (`src/utils/*.test.ts`) keep using `node --test`.
export default mergeConfig(
  viteConfig,
  defineConfig({
    test: {
      environment: "happy-dom",
      include: ["src/**/*.spec.ts"],
    },
  })
);
