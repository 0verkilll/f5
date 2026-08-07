// Dedicated Playwright config for the imagefinder DOM fuzzer. Reuses the shared
// static server (docroot = extension/) on the same fixed port as the main config,
// but points testDir at this fuzz/ directory. Kept separate so the fuzz run never
// interferes with the deterministic E2E suite.
//
// Run from extension/test:
//   npx playwright test --config fuzz/playwright.fuzz.config.js

const { defineConfig } = require("@playwright/test");
const path = require("path");

const PORT = 41739; // match the main config so a reused server health-checks fine
const BASE_URL = `http://127.0.0.1:${PORT}`;

module.exports = defineConfig({
  testDir: __dirname,
  testMatch: /_fuzz\.spec\.js/,
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [["list"]],
  timeout: 120_000, // the fuzz loop runs many iterations in-page
  expect: { timeout: 15_000 },
  use: {
    baseURL: BASE_URL,
    browserName: "chromium",
  },
  webServer: {
    // server.js lives one level up; docroot is the extension dir.
    command: `node ${path.resolve(__dirname, "..", "server.js")} ${PORT}`,
    url: BASE_URL + "/manifest.json",
    reuseExistingServer: true,
    timeout: 30_000,
    cwd: path.resolve(__dirname, ".."),
  },
});
