import { defineConfig } from "@playwright/test";

// E2E tests run against an already-started stack: `make up-core` + `make seed`
// (make test-e2e verifies this before invoking Playwright). Keeping the
// lifecycle outside Playwright means the same stack the learner explores by
// hand is the one under test.
export default defineConfig({
  testDir: ".",
  timeout: 30_000,
  retries: 0,
  reporter: [["list"]],
  use: {
    baseURL: process.env.WEB_BASE_URL ?? "http://localhost:3000",
    trace: "retain-on-failure",
  },
});
