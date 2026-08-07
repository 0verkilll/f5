// The offscreen document hosts the f5 wasm detectors. It runs in an extension
// context (extension CSP allows wasm, host_permissions bypass image CORS), so it
// can fetch any page image and score it without the page's restrictions. It
// fetches each image itself and returns the verdict — only small JSON crosses the
// message boundary, never image bytes.
//
// Two detectors:
//   f5.wasm        (global f5scan)   — fast structural fingerprint + β. Loaded eagerly.
//   f5-neural.wasm (global f5neural) — full neural pipeline matching the binary.
//                                      ~40 MB, lazy-loaded on the first deep scan.

// Eagerly load the light detector.
const fastReady = (async () => {
  const go = new Go();
  const bytes = await (await fetch(chrome.runtime.getURL("f5.wasm"))).arrayBuffer();
  const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
  go.run(instance); // registers globalThis.f5scan, then blocks on select{}
})();

// Lazily load the heavy neural detector on first use (a second, independent Go
// runtime in the same context — it sets its own globalThis.f5neural).
let neuralReady = null;
function ensureNeural() {
  if (!neuralReady) {
    neuralReady = (async () => {
      const go = new Go();
      const bytes = await (await fetch(chrome.runtime.getURL("f5-neural.wasm"))).arrayBuffer();
      const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
      go.run(instance); // registers globalThis.f5neural
    })();
  }
  return neuralReady;
}

function isJPEG(u8) {
  return u8.length >= 3 && u8[0] === 0xff && u8[1] === 0xd8 && u8[2] === 0xff;
}

// fetchJPEG tries each candidate URL in order; returns the first that fetches as a
// JPEG, or null if none are reachable.
async function fetchJPEG(urls) {
  for (const url of Array.isArray(urls) ? urls : []) {
    try {
      const resp = await fetch(url, { credentials: "omit" });
      if (!resp.ok) continue;
      const u8 = new Uint8Array(await resp.arrayBuffer());
      if (!isJPEG(u8)) continue;
      return { u8, url };
    } catch (_) {
      /* CORS / network / decode error — try the next candidate */
    }
  }
  return null;
}

// scanItem runs the FAST structural detector on one item's candidate URLs.
async function scanItem(item, runBeta) {
  const got = await fetchJPEG(item.urls);
  if (!got) return { id: item.id, verdict: "unreachable", level: 0 };
  try {
    const r = JSON.parse(self.f5scan(got.u8, runBeta));
    if (r && !r.error) return { id: item.id, fetchedUrl: got.url, bytes: got.u8.length, ...r };
  } catch (_) {
    /* decoder error */
  }
  return { id: item.id, verdict: "unreachable", level: 0 };
}

// scanItemNeural runs the FULL neural pipeline (binary-grade) on one item.
async function scanItemNeural(item) {
  const got = await fetchJPEG(item.urls);
  if (!got) return { id: item.id, verdict: "unreachable", level: 0 };
  try {
    const r = JSON.parse(self.f5neural(got.u8));
    if (r && !r.error) return { id: item.id, fetchedUrl: got.url, bytes: got.u8.length, ...r };
    return { id: item.id, verdict: "error", level: 0, error: (r && r.error) || "neural scan failed" };
  } catch (e) {
    return { id: item.id, verdict: "error", level: 0, error: String(e) };
  }
}

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (!msg) return false;

  if (msg.type === "offscreenScan") {
    (async () => {
      await fastReady;
      const items = Array.isArray(msg.items) ? msg.items.slice() : [];
      const runBeta = !!msg.runBeta;
      const results = [];
      // Bounded concurrency — the fast detector is light, so a page with many
      // images can be scanned in parallel.
      async function worker() {
        while (items.length) results.push(await scanItem(items.shift(), runBeta));
      }
      await Promise.all(Array.from({ length: 6 }, worker));
      sendResponse({ results });
    })();
    return true;
  }

  if (msg.type === "offscreenDeep") {
    (async () => {
      await ensureNeural();
      const items = Array.isArray(msg.items) ? msg.items.slice() : [];
      // The neural pipeline is CPU-heavy and the wasm runtime is single-threaded,
      // so scanning serially is as fast as "concurrent" and keeps memory bounded.
      const results = [];
      for (const item of items) results.push(await scanItemNeural(item));
      sendResponse({ results });
    })();
    return true;
  }

  return false;
});

// Tell the service worker our listener is attached so it won't send a scan before
// we can receive it (closes the cold-start race). Fire-and-forget.
try {
  chrome.runtime.sendMessage({ type: "offscreenReady" });
} catch (_) {
  /* SW not listening yet — ensureOffscreen's timeout fallback covers this */
}
