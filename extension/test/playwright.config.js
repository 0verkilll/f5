// Playwright config for the F5 Scanner extension E2E suite.
//
// Three projects map to the three test files:
//   - wasm         : instantiates the shipped f5.wasm in a real browser and
//                    checks verdicts on real fixture JPEGs.
//   - imagefinder  : loads the shipped settings.js + imagefinder.js in a real
//                    DOM and checks original-resolution candidate derivation.
//   - extension    : best-effort full MV3 load via launchPersistentContext.
//
// A single static HTTP server (server.js) is booted for the whole run via the
// `webServer` option on a fixed port, with the extension/ directory as docroot.

const { defineConfig } = require("@playwright/test");

// Fixed port so webServer + baseURL agree. Picked high/uncommon to avoid clashes.
const PORT = 41739;
const BASE_URL = `http://127.0.0.1:${PORT}`;

module.exports = defineConfig({
  testDir: "./tests",
  fullyParallel: false, // one shared http server; keep it simple/deterministic
  forbidOnly: !!process.env.CI,
  retries: 0,
  workers: 1,
  reporter: [["list"], ["html", { open: "never" }]],

  timeout: 60_000,
  expect: { timeout: 15_000 },

  use: {
    baseURL: BASE_URL,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },

  // Boot the static server once for the whole run.
  webServer: {
    command: `node server.js ${PORT}`,
    url: BASE_URL + "/manifest.json", // a known-existing file to health-check
    reuseExistingServer: !process.env.CI,
    timeout: 30_000,
    stdout: "pipe",
    stderr: "pipe",
  },

  projects: [
    {
      name: "wasm",
      testMatch: /wasm\.spec\.js/,
      use: { browserName: "chromium" },
    },
    {
      name: "imagefinder",
      testMatch: /imagefinder\.spec\.js/,
      use: { browserName: "chromium" },
    },
    {
      // The extension project manages its own browser context (persistent,
      // with --load-extension), so it doesn't rely on the default page fixture.
      name: "extension",
      testMatch: /extension\.spec\.js/,
      use: { browserName: "chromium" },
    },
    {
      // Neural deep-scan project — also manages its own persistent context.
      // Split out so its long timeout (38 MB wasm + per-image inference) and the
      // existing fast-path extension test stay independent.
      name: "neural",
      testMatch: /neural\.spec\.js/,
      use: { browserName: "chromium" },
    },
  ],
});

module.exports.PORT = PORT;
module.exports.BASE_URL = BASE_URL;
