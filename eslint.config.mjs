import tseslint from "typescript-eslint";

// The frontend and test TypeScript files use erasable syntax only so Node and Vite can load them directly.
// tsc and svelte-check (npm run typecheck) check types and undefined names; ESLint adds the rules below.
const rules = {
  "no-redeclare": "off",
  "@typescript-eslint/no-redeclare": "error",
  "@typescript-eslint/no-unused-vars": ["error", { caughtErrors: "none", argsIgnorePattern: "^_" }],
  "no-dupe-keys": "error",
  "no-constant-condition": ["error", { checkLoops: false }],
  "no-eval": "error",
  "no-implied-eval": "error",
  "no-new-func": "error",
  "no-script-url": "error",
};

export default [
  {
    ignores: ["**/node_modules/**", "public/**", "shell/dist/**", "shell/bin/**", "test/fixtures/**"],
  },
  {
    files: ["test/**/*.ts", "ui/src/**/*.ts", "ui/vite.config.ts"],
    ignores: ["**/*.d.ts"],
    languageOptions: {
      ecmaVersion: 2024,
      sourceType: "module",
      parser: tseslint.parser,
    },
    plugins: { "@typescript-eslint": tseslint.plugin },
    rules,
  },
  {
    files: ["eslint.config.mjs", "shell/**/*.{mjs,cjs}"],
    languageOptions: { ecmaVersion: 2024, sourceType: "module" },
    rules: {
      "no-unused-vars": ["error", { caughtErrors: "none", argsIgnorePattern: "^_" }],
      "no-undef": "off",
      "no-dupe-keys": "error",
      "no-redeclare": "error",
      "no-eval": "error",
      "no-implied-eval": "error",
      "no-new-func": "error",
      "no-script-url": "error",
    },
  },
  {
    files: ["test/**/*.ts", "shell/test/**/*.{mjs,cjs}"],
    rules: {
      "no-script-url": "off",
    },
  },
];
