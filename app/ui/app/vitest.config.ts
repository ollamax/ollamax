import { defineConfig, mergeConfig } from "vite";
import { configDefaults } from "vitest/config";
import path from "path";
import baseConfig from "./vite.config";

export default defineConfig((configEnv) =>
  mergeConfig(
    baseConfig(configEnv),
    defineConfig({
      resolve: {
        alias: {
          "@": path.resolve(__dirname, "./src"),
          "@/gotypes": path.resolve(__dirname, "./codegen/gotypes.gen.ts"),
        },
      },
      test: {
        environment: "node",
        globals: true,
        setupFiles: ["./src/test-setup.ts"],
        ...(configEnv.mode === "browser"
          ? {
              include: ["src/**/*.browser.test.tsx"],
              browser: {
                enabled: true,
                provider: "playwright",
                instances: [{ browser: "chromium" }],
                headless: true,
              },
            }
          : {
              exclude: [...configDefaults.exclude, "**/*.browser.test.tsx"],
              // Cap worker processes so low-memory / high-core machines do not
              // spawn hundreds of node processes just to run 25 test files.
              maxWorkers: 4,
            }),
      },
    }),
  ),
);
