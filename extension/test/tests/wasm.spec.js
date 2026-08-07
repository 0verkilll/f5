// TEST 1 — wasm correctness in a real browser.
//
// Loads the SHIPPED f5.wasm + wasm_exec.js exactly the way extension/offscreen.js
// does (new Go(); fetch f5.wasm; WebAssembly.instantiate; go.run; call f5scan),
// then scans the real fixture JPEGs and asserts the verdict / level the shipped
// detector should produce. This proves the wasm works in a browser (not just in
// a Node harness), which is the most load-bearing piece of the extension.
//
// Expected verdicts were confirmed against the Go detect.Signatures path on the
// exact fixture bytes:
//   f5jar.jpg     -> verdict "f5_fingerprint", level 3  (score 1.000, 4:2:0)
//   pixelknot.jpg -> level >= 2                          (this fixture scores 3)
//   clean.jpg     -> verdict "clean", level 0            (score 0.250, 4:2:0)
//   sub422.jpg    -> verdict "ruled_out", level 0        (4:2:2 chroma -> ruled out)

const { test, expect } = require("@playwright/test");

test.describe("f5.wasm in-browser detector", () => {
  test.beforeEach(async ({ page }) => {
    // Surface page errors (e.g. wasm instantiation failure) into the test log.
    page.on("pageerror", (err) => console.error("[pageerror]", err.message));
    await page.goto("/test/fixtures/wasm-host.html");
    // Wait for the wasm to register f5scan.
    await page.waitForFunction(() => window.__f5Ready !== undefined);
    await page.evaluate(() => window.__f5Ready);
    expect(await page.evaluate(() => typeof self.f5scan)).toBe("function");
  });

  test("f5jar.jpg -> f5_fingerprint, level 3", async ({ page }) => {
    const r = await page.evaluate(() => window.__scanFixture("f5jar.jpg", false));
    expect(r.error).toBeUndefined();
    expect(r.subsampling).toBe("4:2:0");
    expect(r.verdict).toBe("f5_fingerprint");
    expect(r.level).toBe(3);
  });

  test("pixelknot.jpg -> level >= 2 (carrier flagged)", async ({ page }) => {
    const r = await page.evaluate(() => window.__scanFixture("pixelknot.jpg", false));
    expect(r.error).toBeUndefined();
    expect(r.subsampling).toBe("4:2:0");
    expect(r.level).toBeGreaterThanOrEqual(2);
    // Whatever the exact graduation, it must be a positive carrier verdict.
    expect(["f5_fingerprint", "partial_fingerprint", "beta_hit"]).toContain(r.verdict);
  });

  test("clean.jpg -> clean, level 0", async ({ page }) => {
    const r = await page.evaluate(() => window.__scanFixture("clean.jpg", false));
    expect(r.error).toBeUndefined();
    expect(r.verdict).toBe("clean");
    expect(r.level).toBe(0);
  });

  test("sub422.jpg -> ruled_out (non-4:2:0 chroma)", async ({ page }) => {
    const r = await page.evaluate(() => window.__scanFixture("sub422.jpg", false));
    expect(r.error).toBeUndefined();
    expect(r.subsampling).not.toBe("4:2:0");
    expect(r.verdict).toBe("ruled_out");
    expect(r.level).toBe(0);
  });

  test("runBeta=true adds beta_* fields without changing a strong f5 verdict", async ({
    page,
  }) => {
    const r = await page.evaluate(() => window.__scanFixture("f5jar.jpg", true));
    expect(r.error).toBeUndefined();
    // β fields are present when runBeta is requested.
    expect(r).toHaveProperty("beta_detected");
    expect(r).toHaveProperty("beta_confidence");
    // A level-3 structural hit is not downgraded by β.
    expect(r.verdict).toBe("f5_fingerprint");
    expect(r.level).toBe(3);
  });
});
