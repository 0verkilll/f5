# F5 Scanner — Chrome / Brave extension

Scans the JPEGs on every page you visit for the **f5.jar / PixelKnot steganography
encoder fingerprint** — i.e. images that *could* hold a hidden F5 payload — and
outlines them with a gold border. The detector is the `f5` engine compiled to
WebAssembly and runs **entirely on your machine**; no image ever leaves the browser.

## Install (unpacked)
1. Build the wasm + runtime: `./scripts/build_extension.sh` (from the repo root).
   This produces `extension/f5.wasm` and `extension/wasm_exec.js`.
2. Open `chrome://extensions` (or `brave://extensions`).
3. Enable **Developer mode** (top-right).
4. **Load unpacked** → select the `extension/` folder.
5. Browse. Pages auto-scan; flagged images get a gold border and a summary panel
   appears bottom-right. Click the toolbar icon for controls.

## Features
- **Auto-scan every image** (on by default) — every JPEG on the page is checked as
  soon as it finishes loading.
- **Golden border** — flagged images are outlined in gold: a solid bright border +
  glow for a strong f5.jar fingerprint, a dashed border for a partial / β hit.
  Toggle it on/off in the popup or options.
- **Targets the original, not the thumbnail** — on news sites and CDNs the displayed
  image is a downscaled copy; the scanner resolves the full-resolution original
  (from `srcset`, lazy-load attributes, lightbox `<a>` links, and CDN/WordPress URL
  patterns) and scans *that*. Toggle with **Target originals**.
- **View all images** — a full gallery tab listing every scanned image with verdict,
  size, dimensions, subsampling, structural score, and a detail view with links to
  the original. Filter by All / Flagged / Strong / Partial / Clean / Unreachable.
- **Show all scanned** (optional) — a faint outline on every checked image so you can
  see coverage, not just the flags.
- **Deep scan (β)** — also runs the slower Fridrich β attack. Opt-in, per the toolbar
  button or the **Deep scan** toggle.
- **Options page** — all toggles plus the minimum image size, with a reset.

## Controls
- **Toolbar popup** — live counts for the current tab, quick toggles, **Rescan**,
  **Deep scan (β)**, **View all images**, and a gear → options.
- **In-page panel** — bottom-right summary of flagged images; click a row to jump to
  the image; buttons to open the gallery or rescan.
- **Options** (`chrome://extensions` → Details → Extension options, or the popup gear).

## Two detectors: fast live scan + neural deep scan
The extension ships **two** wasm detectors:

- **`f5.wasm`** (5.5 MB, loaded eagerly) — the *fast* path: structural
  f5.jar/PixelKnot fingerprint + chroma rule-out (+ optional β attack). Runs on
  **every image, live**, in milliseconds. This is what the gold borders and the
  auto-scan use.
- **`f5-neural.wasm`** (~38 MB, lazy-loaded on first use) — the **full pipeline,
  identical to the `f5` binary**: the embedded neural ensemble + recompression gate
  + the same fused verdict (`F5_DETECTED` / `SUSPECTED` / `CLEAN` / `ARTIFACT` /
  `SKIP`). It runs on demand via **"Neural deep scan"** (popup) or **"Deep scan
  (neural)"** (in-page panel). At ~1.5–2 s per image it's too slow for live scanning,
  so it's reserved for a deliberate deep pass — but its verdict is the authoritative,
  binary-grade answer (verified byte-for-byte against the CLI).

| signal | speed | what it answers |
|--------|-------|-----------------|
| structural fingerprint | instant | was this made by f5.jar / PixelKnot? |
| β attack (opt-in) | ~100ms | does the histogram show LSB-matching? |
| **neural deep scan** | ~2s/img | **does this likely carry F5? (binary-grade)** |

Neural verdicts, strongest → weakest:
- **F5 detected** (gold) — high neural confidence WITH a structural fingerprint, or
  ≥0.95 without one. The strong signal.
- **Suspected** (amber) — the neural net flags F5 (p_stego ≥ 0.71) but there's no
  fingerprint to confirm and it's below the high-confidence bar. A **triage** signal
  ("worth trying the password"), NOT a confirmation — this band also fires on clean
  double-compressed images, so verify before trusting it.
- **Recompressed / ARTIFACT** (muted) — a lossy web re-save where F5 can't be judged.

The neural pipeline is encoder-invariant — it also catches F5 re-saved through
mozjpeg/Apple/libjpeg, which the structural fingerprint alone misses. (Known limit:
a double-compressed cross-encoder carrier can be statistically indistinguishable
from a clean double-compressed image; those surface as Suspected, not detected.)

## What a flag means
A structural fingerprint means the file was produced by an F5 tool and *could* carry
a hidden message — **not** that it definitely does. A neural **F5 detected** is the
binary-grade likelihood that a payload is present. Either way, confirming and reading
a payload requires the password (extraction), which the extension does not attempt.
Most web/CDN images are recompressed (no fingerprint, often ARTIFACT) and read clean.

## Limitations
- The neural deep scan is on-demand only (too slow for live all-image scanning).
  Live scanning uses the fast structural path.
- Images a site blocks via CORS *and* that aren't reachable through the extension's
  host permissions are listed as **unreachable**.

## Rebuild after changing the detector
`./scripts/build_extension.sh`, then at `chrome://extensions` **reload the
extension** — and **hard-refresh any open page** you want to re-scan. The offscreen
document caches the 38 MB neural wasm, so a plain extension reload alone may keep
serving the previous build's verdicts until the page is reloaded.

## File map
| file | role |
|------|------|
| `manifest.json` | MV3 manifest (offscreen + storage perms, `<all_urls>`) |
| `settings.js` | shared settings defaults + storage helpers (all contexts) |
| `imagefinder.js` | image discovery + original-resolution (content script) |
| `content.js` / `content.css` | scan orchestration, gold borders, in-page panel |
| `sw.js` | service worker — routes scans, stores results, opens gallery |
| `offscreen.html` / `offscreen.js` | hosts both wasms, fetches + scores images |
| `popup.html` / `popup.js` | toolbar control surface |
| `options.html` / `options.js` | full settings page |
| `gallery.html` / `gallery.js` / `gallery.css` | "view all images" audit gallery |
| `f5.wasm` | fast structural detector (`cmd/wasm`, built artifact) |
| `f5-neural.wasm` | full neural pipeline (`cmd/wasmneural`, built artifact) |
| `wasm_exec.js` | Go wasm runtime shim (built artifact) |
| `test/` | Playwright E2E + fuzz suites |
