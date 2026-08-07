// TEST 2 — imagefinder.js original-resolution logic in a real DOM.
//
// Loads the SHIPPED settings.js + imagefinder.js into a real browser DOM (the
// same globals the content script gets) and exercises F5ImageFinder.collect()
// against a fixture page full of tricky <img> arrangements. This is pure DOM/URL
// logic — exactly where real resolver bugs hide — so the assertions are precise.
//
// Rules under test (targetOriginals:true, minSize:64):
//   - plain img                      -> displaySrc is a candidate
//   - srcset (400/800/1600w)         -> largest (1600w) is candidates[0]
//   - data-src lazy attr             -> lazy original is a candidate
//   - <a href=full><img src=thumb>   -> the anchor original is a candidate
//   - WordPress photo-1024x768.jpg   -> photo.jpg is a candidate
//   - CDN ?w=300&h=200               -> stripped-param original is a candidate
//   - tiny 10x10 img                 -> filtered out by minSize (no candidate)

const { test, expect } = require("@playwright/test");

let candidates; // array of plain candidate objects from the page
let byEl; // map: fixture img id -> candidate object

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  page.on("pageerror", (err) => console.error("[pageerror]", err.message));
  await page.goto("/test/fixtures/imagefinder-host.html");
  await page.waitForFunction(
    () => window.__candidates !== undefined || window.__finderError !== null
  );

  const finderError = await page.evaluate(() => window.__finderError);
  expect(finderError, "collect() threw: " + finderError).toBeNull();

  candidates = await page.evaluate(() => window.__candidates);
  const defaults = await page.evaluate(() => ({
    targetOriginals: window.__defaultsTargetOriginals,
    minSize: window.__defaultsMinSize,
  }));
  // Sanity: confirm the shipped defaults are what we expect to be exercising.
  expect(defaults.targetOriginals).toBe(true);
  expect(defaults.minSize).toBe(64);

  byEl = {};
  for (const c of candidates) byEl[c.elId] = c;
  await page.close();
});

test("collect returns candidate objects with candidate URL lists", () => {
  expect(Array.isArray(candidates)).toBe(true);
  expect(candidates.length).toBeGreaterThan(0);
  for (const c of candidates) {
    expect(Array.isArray(c.candidates)).toBe(true);
    expect(c.candidates.length).toBeGreaterThan(0);
    expect(c.candidates.length).toBeLessThanOrEqual(6); // MAX_CANDIDATES
    expect(c.scanUrl).toBe(c.candidates[0]); // scanUrl is the best candidate
  }
});

test("plain img: displaySrc is a candidate", () => {
  const c = byEl["plain"];
  expect(c, "plain img not collected").toBeTruthy();
  expect(c.candidates).toContain("https://example.com/images/plain.jpg");
});

test("srcset: largest (1600w) entry is candidates[0]", () => {
  const c = byEl["responsive"];
  expect(c, "responsive img not collected").toBeTruthy();
  // The largest width descriptor wins, and with no anchor it is the top candidate.
  expect(c.candidates[0]).toBe("https://cdn.example.com/img/large.jpg");
  // The thumbnail it was displayed at should NOT be chosen as the scan target.
  expect(c.scanUrl).not.toBe("https://cdn.example.com/img/small.jpg");
});

test("lazy data-src: original is a candidate", () => {
  const c = byEl["lazy"];
  expect(c, "lazy img not collected").toBeTruthy();
  expect(c.candidates).toContain("https://cdn.example.com/img/lazy-original.jpg");
});

test("lightbox: parent <a href> original is a candidate (and chosen first)", () => {
  const c = byEl["lightboxImg"];
  expect(c, "lightbox img not collected").toBeTruthy();
  expect(c.candidates).toContain("https://gallery.example.com/full/photo.jpg");
  // Anchor original outranks the thumbnail and is reported as kind "anchor".
  expect(c.candidates[0]).toBe("https://gallery.example.com/full/photo.jpg");
  expect(c.kind).toBe("anchor");
});

test("WordPress -1024x768 suffix dropped -> photo.jpg is a candidate", () => {
  const c = byEl["wordpress"];
  expect(c, "wordpress img not collected").toBeTruthy();
  expect(c.candidates).toContain(
    "https://blog.example.com/wp-content/uploads/2026/06/photo.jpg"
  );
});

test("CDN ?w=300&h=200 stripped -> param-free original is a candidate", () => {
  const c = byEl["cdn"];
  expect(c, "cdn img not collected").toBeTruthy();
  // stripResizeParams removes w/h/q; only the bare media path should remain.
  const stripped = c.candidates.find(
    (u) => u.startsWith("https://images.example.com/media/cat.jpg") && !/[?&]w=/.test(u)
  );
  expect(stripped, "no param-stripped candidate found: " + JSON.stringify(c.candidates)).toBeTruthy();
  // No resize params should survive in the chosen original.
  expect(stripped).not.toMatch(/[?&](w|h|q)=/);
});

test("tiny 10x10 img is filtered out by minSize", () => {
  expect(byEl["tiny"], "tiny img should have been filtered by minSize").toBeUndefined();
});
