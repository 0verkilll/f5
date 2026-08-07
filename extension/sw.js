// Service worker: routes scan requests from content scripts / popup to the
// offscreen document (which hosts the wasm detectors), persists the last scan per
// tab for the gallery, and opens the gallery tab on request. MV3 service workers
// are ephemeral, so the offscreen doc is (re)created lazily per request.
//
// Two scan routes: "scanUrls" → the fast structural detector (offscreenScan);
// "deepScan" → the heavy neural pipeline (offscreenDeep). Both go through the
// offscreen doc, which is only ready to receive once its onMessage listener has
// attached — so ensureOffscreen() waits for an explicit readiness handshake to
// avoid the cold-start race where a freshly-created doc drops the first message.

let creating = null;
let readyResolve = null;
let readyPromise = newReady();

function newReady() {
  return new Promise((resolve) => {
    readyResolve = resolve;
  });
}

function delay(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

async function ensureOffscreen() {
  // If the doc already exists from an earlier call, its listener attached long
  // ago — no need to wait on the handshake (which we may have missed across an SW
  // restart anyway).
  if (await chrome.offscreen.hasDocument()) return;

  readyPromise = newReady();
  if (!creating) {
    creating = chrome.offscreen
      .createDocument({
        url: "offscreen.html",
        reasons: ["WORKERS"],
        justification: "Run the f5 wasm detectors to scan page JPEGs.",
      })
      .catch(async (e) => {
        // Lost a creation race ("Only a single offscreen document may be
        // created"): if a doc now exists, treat it as success. (P2-1)
        if (await chrome.offscreen.hasDocument()) return;
        throw e;
      })
      .finally(() => {
        creating = null;
      });
  }
  await creating;
  // Wait for offscreen.js to signal its listener is attached, with a timeout
  // fallback so a missed handshake degrades to a best-effort send rather than a
  // hang. (P0-1)
  await Promise.race([readyPromise, delay(2500)]);
}

// scanOnce sends a scan message to the offscreen doc, retrying once if the first
// send comes back empty (the listener may have attached a beat late).
async function scanOnce(type, msg) {
  await ensureOffscreen();
  let res = await chrome.runtime.sendMessage({ type, items: msg.items || [], runBeta: !!msg.runBeta });
  if (!res || !res.results) {
    await Promise.race([readyPromise, delay(300)]);
    res = await chrome.runtime.sendMessage({ type, items: msg.items || [], runBeta: !!msg.runBeta });
  }
  return res || { results: [] };
}

async function handleStoreScan(payload, tabId) {
  if (tabId == null) return { ok: false };
  try {
    await chrome.storage.session.set({ ["scan_" + tabId]: payload });
    return { ok: true };
  } catch (e) {
    return { ok: false, error: String(e) };
  }
}

async function openGallery(tabId) {
  if (tabId == null) return { ok: false };
  try {
    await chrome.tabs.create({ url: chrome.runtime.getURL("gallery.html?tab=" + tabId) });
    return { ok: true };
  } catch (e) {
    return { ok: false, error: String(e) };
  }
}

chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
  const tabId = sender.tab && sender.tab.id;
  switch (msg && msg.type) {
    case "offscreenReady":
      if (readyResolve) readyResolve();
      sendResponse({ ok: true });
      return false;
    case "scanUrls":
      scanOnce("offscreenScan", msg)
        .then(sendResponse)
        .catch((e) => sendResponse({ results: [], error: String(e) }));
      return true;
    case "deepScan":
      scanOnce("offscreenDeep", msg)
        .then(sendResponse)
        .catch((e) => sendResponse({ results: [], error: String(e) }));
      return true;
    case "storeScan":
      handleStoreScan(msg.payload, tabId).then(sendResponse);
      return true;
    case "openGallery":
      openGallery(tabId).then(sendResponse);
      return true;
    default:
      return false; // not ours (offscreenScan/offscreenDeep are handled in the offscreen doc)
  }
});

// Tidy up stored scans when a tab goes away.
chrome.tabs.onRemoved.addListener((tabId) => {
  chrome.storage.session.remove("scan_" + tabId).catch(() => {});
});
