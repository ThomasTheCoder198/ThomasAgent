import tseslint from "typescript-eslint";

export default tseslint.config({ ignores: ["node_modules/**"] }, ...tseslint.configs.recommended, {
  files: ["src/**/*.ts"],
  rules: {
    "@typescript-eslint/no-magic-numbers": [
      "error",
      { ignore: [0, 1, -1], ignoreReadonlyClassProperties: true, ignoreDefaultValues: true },
    ],
  },
});
