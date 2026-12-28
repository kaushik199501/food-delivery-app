import { defineConfig } from "vitest/config";

// Unit tests cover plain TypeScript in src/lib; screens are checked on a device.
export default defineConfig({ test: { include: ["src/lib/**/*.test.ts"] } });
