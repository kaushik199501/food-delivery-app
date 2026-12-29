import base from "@fd/config/eslint";
import reactHooks from "eslint-plugin-react-hooks";

export default [
  ...base,
  reactHooks.configs.flat["recommended-latest"] ?? reactHooks.configs.flat.recommended,
  { ignores: [".next/**", "next-env.d.ts"] },
];
