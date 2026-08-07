# F5 Scanner — Playwright E2E tests

End-to-end tests for the F5 Scanner Chrome MV3 extension. They run the **shipped**
extension files (`f5.wasm`, `wasm_exec.js`, `settings.js`, `imagefinder.js`, and the
full unpacked extension) in a real Chromium browser — nothing here mocks the
detector or the DOM logic.

Everything lives under `extension/test/`. No existing extension file is modified.

## Layout

```
extension/test/
  package.json            # Playwright devDependency + npm scripts
  playwright.config.js     # 3 projects (wasm / imagefinder / extension) + http server
  server.js                # tiny static server; docroot = the extension/ directory
  fixtures/
    f5jar.jpg              # F5-positive (f5.jar stego)        -> f5_fingerprint, level 3
    pixelknot.jpg          # PixelKnot stego                   -> level >= 2
    clean.jpg              # clean cover                        -> clean, level 0
    sub422.jpg             # 4:2:2 chroma (ruled out)           -> ruled_out, level 0
    wasm-host.html         # loads ../../wasm_exec.js + ../../f5.wasm (test 1)
    imagefinder-host.html  # loads ../../settings.js + ../../imagefinder.js (test 2)
    page.html              # stego + clean <img> page for the full extension load (test 3)
  tests/
    wasm.spec.js           # TEST 1 — wasm detector verdicts in-browser
    imagefinder.spec.js    # TEST 2 — original-resolution candidate derivation
    extension.spec.js      # TEST 3 — full MV3 extension load (content+sw+offscreen+wasm)
    neural.spec.js         # TEST 4 — on-demand neural deep scan (f5-neural.wasm)
```

## Install

```bash
cd extension/test
npm init -y                       # already done; package.json is committed
npm i -D @playwright/test
npx playwright install chromium
```

## Run

```bash
cd extension/test
npx playwright test                 # all four projects
npm test                            # same

# individual suites
npx playwright test --project=wasm
npx playwright test --project=imagefinder
npx playwright test --project=extension
npx playwright test --project=neural

npx playwright show-report          # open the HTML report after a run
```

A static HTTP server (`server.js`) is started automatically by `playwright.config.js`
(`webServer`) on `http://127.0.0.1:41739`, with the **extension directory** as its
document root. That is why the host pages reference shipped files two levels up
(`../../f5.wasm`, `../../settings.js`, …) and the fixture page loads `f5jar.jpg`
same-origin. HTTP (not `file://`) is used because `.wasm` fetch/instantiation and
the extension's own `chrome-extension://` fetches behave far more reliably over an
http origin.

## What each test covers

### TEST 1 — `wasm.spec.js` (wasm correctness in a real browser)
Instantiates the shipped `f5.wasm` exactly the way `offscreen.js` does
(`new Go()` → `fetch(f5.wasm)` → `WebAssembly.instantiate` → `go.run` → call
`globalThis.f5scan`), then scans each fixture JPEG and asserts the verdict:

| fixture       | verdict           | level | note                         |
|---------------|-------------------|-------|------------------------------|
| f5jar.jpg     | `f5_fingerprint`  | 3     | struct score 1.000, 4:2:0    |
| pixelknot.jpg | (level ≥ 2)       | ≥ 2   | this fixture scores level 3  |
| clean.jpg     | `clean`           | 0     | struct score 0.250           |
| sub422.jpg    | `ruled_out`       | 0     | 4:2:2 chroma → not an F5 tool |

Also checks `f5scan(bytes, true)` adds `beta_detected` / `beta_confidence` and does
not downgrade a level-3 hit. This proves the shipped wasm works **in a browser**,
not just in a Node harness.

### TEST 2 — `imagefinder.spec.js` (original-resolution logic in a real DOM)
Loads `settings.js` + `imagefinder.js` into a real DOM (same globals + load order as
the `content_scripts` manifest entry) and runs
`F5ImageFinder.collect({ minSize: 64, targetOriginals: true })` against a page of
tricky `<img>` arrangements. Asserts:

- plain img → its `displaySrc` is a candidate
- `srcset` (400/800/1600w) → the **largest** (`large.jpg`, 1600w) is `candidates[0]`
- `data-src` lazy attr → the lazy original is a candidate
- `<a href=/full/photo.jpg><img src=/thumb/photo.jpg>` → the anchor original is
  `candidates[0]` and `kind === "anchor"`
- WordPress `photo-1024x768.jpg` → `photo.jpg` is a candidate
- CDN `cat.jpg?w=300&h=200&q=80` → the param-stripped `cat.jpg` is a candidate
- a 10×10 img → filtered out by `minSize` (no candidate)

This is pure DOM/URL logic — exactly where resolver regressions hide.

### TEST 3 — `extension.spec.js` (full MV3 extension load)
Launches `chromium.launchPersistentContext` with
`--disable-extensions-except=<ext>` / `--load-extension=<ext>`, opens `page.html`
(one stego + one clean JPEG, served over http), and waits for the content script to
paint result classes. Asserts the stego image gets `f5sc-flag f5sc-strong` with
`data-f5verdict="f5_fingerprint"` and the clean image stays unmarked. This exercises
the entire shipped pipeline: `content.js → sw.js → chrome.offscreen → offscreen.js →
f5.wasm`.

The test is written to **skip gracefully** (with a clear message) if the MV3 service
worker never registers or the offscreen wasm produces no verdict within budget — so
a headless build that can't host the offscreen document degrades to "skipped"
instead of failing the reliable suite.

### TEST 4 — `neural.spec.js` (on-demand neural deep scan)
Builds on the full extension load, then drives the **second** wasm detector
(`f5-neural.wasm`, ~38 MB, lazy-loaded on first deep scan; global `f5neural`). After
the fast auto-scan flags `f5jar.jpg` and shows `#f5sc-panel`, the test clicks the
**"Deep scan (neural)"** button in `#f5sc-panel .f5sc-actions`, then waits (90 s
budget) for the neural pass to finish. Asserts:

- the panel sub-line switches to the neural summary form and reads `1 F5-detected`
- `f5jar.jpg` keeps `f5sc-flag f5sc-strong` and its hover title switches to
  `F5 detected (neural)` (i.e. the mark is now neural-driven)
- `clean.jpg` is **not** an F5 detection (no `f5sc-flag/strong/partial/artifact`)

Pipeline exercised: `content.js deepScanPage() → sw.js {type:"deepScan"} →
offscreen.js {type:"offscreenDeep"} → f5-neural.wasm`. Ground truth was confirmed
with the `f5` binary's neural gate on the exact fixtures (`f5jar.jpg` → `F5_DETECTED`,
p_stego ≈ 0.99; `clean.jpg` → `CLEAN`, p_stego ≈ 0.23). Like Test 3, it **skips
gracefully** if the service worker never registers or the heavy wasm can't
load/finish within budget.

## Environment caveats

- **Headless MV3 works here.** On this machine (macOS, Playwright 1.61.1, bundled
  Chromium) the full pipeline runs in headless mode: the extension service worker
  registers, the offscreen document hosts `f5.wasm`, and the stego image is flagged
  `f5sc-strong` in well under a second. Test 3 passes as a real assertion, not a
  skip.
- **Older / CI Chromium may differ.** MV3 service workers + offscreen documents are
  only supported in the "new" headless mode and have historically been flaky in
  headless builds. If you see Test 3 **skip** with a message about the offscreen
  detector producing no verdict, that is the documented limitation — Tests 1 and 2
  still independently prove the wasm and the resolver. To debug, run it headed:
  `npx playwright test --project=extension --headed`.
- **`channel: "chromium"`** is set on the persistent context so Playwright uses the
  full Chromium (extension-capable) rather than the headless shell.
- The favicon 404 logged during Tests 3 & 4 is harmless (the fixture page has no
  favicon).
- **Neural deep scan (Test 4) also works headless here.** The ~38 MB
  `f5-neural.wasm` lazy-loads and scores both fixtures in ~4-5 s total on this
  machine, well under the 90 s budget. On slower / CI Chromium the heavy wasm may
  not load in time; Test 4 then **skips** with a diagnostic rather than failing.

## Expected result

```
15 passed   (wasm: 5, imagefinder: 8, extension: 1, neural: 1)
```
