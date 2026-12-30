// The lint rules of guideline 5.3 with the limits of chapter 2, the same for every TypeScript unit.

import process from "node:process";

import eslint from "@eslint/js";
import { defineConfig } from "eslint/config";
import typescript from "typescript-eslint";

import { documentation } from "./documentation.ts";

export default defineConfig([
  { ignores: ["**/generated/"] },
  {
    files: ["**/*.{ts,tsx,js}"],
    extends: [eslint.configs.recommended, typescript.configs.strictTypeChecked],
    plugins: { mycelvion: documentation },
    linterOptions: { reportUnusedDisableDirectives: "error" },
    languageOptions: {
      // Every file is checked with the nearest tsconfig.json, as the compiler does it.
      parserOptions: { projectService: true, tsconfigRootDir: process.cwd() },
    },
    rules: {
      complexity: ["error", 15],
      "max-depth": ["error", 4],
      "max-lines": ["error", 500],
      "max-lines-per-function": ["error", 80],
      "max-params": ["error", 5],
      "mycelvion/documented": "error",
      "mycelvion/header": "error",
      "mycelvion/line-length": "error",
      // A new state must not pass silently through code that was written before it.
      "@typescript-eslint/switch-exhaustiveness-check": "error",
      // The runner of Node.js waits for its tests by itself.
      "@typescript-eslint/no-floating-promises": [
        "error",
        {
          allowForKnownSafeCalls: [
            { from: "package", name: ["describe", "test"], package: "node:test" },
          ],
        },
      ],
    },
  },
]);
