// Popup: the main control surface for the F5 Scanner extension.
// Loaded as a plain (non-module) script after settings.js, so the settings
// globals (f5GetSettings / f5SetSettings / F5_SETTING_LABELS) already exist.
//
// Responsibilities:
//  - show a live summary of the ACTIVE TAB (talks to the content script),
//  - expose quick-toggle switches for the most-used settings,
//  - drive Rescan / Deep scan / View-all-images / Settings actions.
//
// Hard rule: never let a thrown chrome.* call blank the popup. Every chrome.*
// touch is wrapped; if there's no scannable tab we still render toggles + footer.

"use strict";

// Quick-toggle switches we surface in the popup (in display order).
const QUICK_TOGGLES = ["goldenBorder", "highlightAll", "targetOriginals", "deepScan"];

// Sensible fallbacks if settings.js didn't ship a label for a key.
const FALLBACK_LABELS = {
  goldenBorder: { title: "Golden border", desc: "Outline flagged images in gold." },
  highlightAll: { title: "Show all scanned", desc: "Faint outline on every checked image." },
  targetOriginals: { title: "Target originals", desc: "Scan the full-res original, not the thumbnail." },
  deepScan: { title: "Deep scan (β)", desc: "Also run the slower β attack. More thorough." },
};

// ---- tiny DOM helpers ------------------------------------------------------

function $(id) {
  return document.getElementById(id);
}

function labelFor(key) {
  try {
    if (typeof F5_SETTING_LABELS !== "undefined" && F5_SETTING_LABELS[key]) {
      return F5_SETTING_LABELS[key];
    }
  } catch (_) {
    /* settings.js missing — fall through */
  }
  return FALLBACK_LABELS[key] || { title: key, desc: "" };
}

// ---- active-tab plumbing ---------------------------------------------------

// Returns the active tab object, or null on any failure.
async function getActiveTab() {
  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    return tab || null;
  } catch (_) {
    return null;
  }
}

// True only for http(s) pages — the only pages our content script runs on.
function isScannable(tab) {
  return !!tab && /^https?:/i.test(tab.url || "");
}

// Send a message to the content script in `tabId`. Resolves to the reply, or
// null if the content script isn't present / errored. Guards lastError so an
// unanswered message never throws into the console as an uncaught error.
function sendToTab(tabId, msg) {
  return new Promise((resolve) => {
    try {
      chrome.tabs.sendMessage(tabId, msg, (reply) => {
        // Touch lastError to swallow "Receiving end does not exist".
        const err = chrome.runtime && chrome.runtime.lastError;
        if (err) {
          resolve(null);
          return;
        }
        resolve(reply || null);
      });
    } catch (_) {
      resolve(null);
    }
  });
}

// ---- summary rendering -----------------------------------------------------

const summaryEl = () => $("summary");

function renderMessage(text) {
  summaryEl().innerHTML = `<div class="muted-line"></div>`;
  summaryEl().firstChild.textContent = text;
}

// Render a Summary object (see EXT_SPEC). Defensive about missing fields so a
// malformed reply degrades to zeros rather than throwing.
function renderSummary(s) {
  if (!s || typeof s !== "object" || s.total == null) {
    renderMessage("Open a normal web page to scan.");
    return;
  }

  const counts = s.counts || {};
  const flagged = Array.isArray(s.flagged) ? s.flagged : [];
  // Prefer the authoritative counts block; fall back to deriving from flagged[].
  const strong =
    counts.strong != null
      ? counts.strong
      : flagged.filter((r) => r && (r.level === 3 || r.verdict === "f5_fingerprint")).length;
  const partial =
    counts.partial != null ? counts.partial : Math.max(0, flagged.length - strong);

  const scored = s.scored != null ? s.scored : counts.total != null ? counts.total : 0;
  const total = s.total != null ? s.total : counts.total != null ? counts.total : 0;
  const flaggedCount = strong + partial;

  // Neural counts (present once a deep scan has run). Prefer the counts block.
  const hasNeural =
    counts.f5detected != null || counts.suspected != null || counts.artifact != null;
  const f5detected = num0(counts.f5detected);
  const suspected = num0(counts.suspected);
  const artifact = num0(counts.artifact);

  let html = "";
  html += row("JPEGs scanned", `${scored} / ${total}`, "");

  // When neural results exist, lead with the authoritative neural detection.
  if (hasNeural) {
    html += statBig("F5 detected (neural)", f5detected, f5detected > 0 ? "gold" : "muted");
    html += row("Suspected (neural)", `${suspected}`, suspected > 0 ? "suspect" : "muted");
    html += row("Recompressed (artifact)", `${artifact}`, "muted");
  }

  html += statBig("Strong F5 fingerprint", strong, strong > 0 ? "strong" : "gold");
  html += row("Partial / β", `${partial}`, "partial");

  if (hasNeural && f5detected === 0 && suspected === 0 && scored > 0) {
    html += `<div class="ok-line">No F5 payload detected by neural scan.</div>`;
  } else if (!hasNeural && flaggedCount === 0 && scored > 0) {
    html += `<div class="ok-line">No fingerprints found.</div>`;
  }

  summaryEl().innerHTML = html;
}

// Coerce a possibly-missing numeric count to 0.
function num0(v) {
  return typeof v === "number" && isFinite(v) ? v : 0;
}

function row(label, value, cls) {
  return (
    `<div class="stat"><span>${esc(label)}</span>` +
    `<b class="${cls}">${esc(value)}</b></div>`
  );
}

function statBig(label, value, cls) {
  return (
    `<div class="stat big"><span>${esc(label)}</span>` +
    `<b class="${cls}">${esc(value)}</b></div>`
  );
}

function esc(v) {
  return String(v).replace(/[&<>"]/g, (c) =>
    ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c])
  );
}

// ---- toggles ---------------------------------------------------------------

let SETTINGS = null; // last-known resolved settings

function buildToggles(settings) {
  const wrap = $("toggles");
  if (!wrap) return;
  wrap.innerHTML = "";

  for (const key of QUICK_TOGGLES) {
    const meta = labelFor(key);

    const rowEl = document.createElement("div");
    rowEl.className = "toggle";

    const label = document.createElement("div");
    label.className = "label";
    const t = document.createElement("div");
    t.className = "t-title";
    t.textContent = meta.title || key;
    label.appendChild(t);
    if (meta.desc) {
      const d = document.createElement("div");
      d.className = "t-desc";
      d.textContent = meta.desc;
      label.appendChild(d);
    }

    const sw = document.createElement("label");
    sw.className = "switch";
    const input = document.createElement("input");
    input.type = "checkbox";
    input.checked = !!settings[key];
    input.dataset.key = key;
    input.addEventListener("change", () => onToggle(key, input.checked));
    const track = document.createElement("span");
    track.className = "track";
    const knob = document.createElement("span");
    knob.className = "knob";
    sw.appendChild(input);
    sw.appendChild(track);
    sw.appendChild(knob);

    rowEl.appendChild(label);
    rowEl.appendChild(sw);
    wrap.appendChild(rowEl);
  }
}

// Persist a toggle change, then nudge the active tab to re-apply visuals live.
async function onToggle(key, value) {
  if (SETTINGS) SETTINGS[key] = value;
  try {
    await f5SetSettings({ [key]: value });
  } catch (_) {
    /* storage unavailable; keep going with in-memory value */
  }
  // Live visual updates (borders/highlight) only matter for the active tab.
  // deepScan has no live effect beyond persisting, but a no-op ping is harmless.
  const tab = await getActiveTab();
  if (isScannable(tab)) {
    await sendToTab(tab.id, { type: "applySettings" });
  }
}

// ---- scanning actions ------------------------------------------------------

let busy = false;
let pollTimer = null; // setInterval handle for live deep-scan polling

function setBusy(on, label) {
  busy = on;
  for (const id of ["rescan", "deep", "gallery"]) {
    const b = $(id);
    if (b) b.disabled = on;
  }
  if (on && label) renderMessage(label);
}

// Stop any in-flight progress poll. Idempotent; safe to call repeatedly and on
// unload, so the interval never outlives the popup.
function stopPolling() {
  if (pollTimer != null) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
}

// Roughly ~2s of work per remaining image; format as a compact ETA string.
function etaFor(remaining) {
  const secs = Math.max(0, remaining) * 2;
  return `~${secs}s left`;
}

// Render the in-flight deep-scan progress view: a determinate bar with a label
// above it and a live F5-detected count below. Built with DOM nodes so any
// page-derived value stays text, never markup.
function renderProgress(done, total, f5detected) {
  const d = num0(done);
  const t = num0(total);
  const remaining = Math.max(0, t - d);
  const pct = t > 0 ? Math.min(100, Math.round((d / t) * 100)) : 0;

  const root = summaryEl();
  root.innerHTML = "";

  const wrap = document.createElement("div");
  wrap.className = "progress-wrap";

  const label = document.createElement("div");
  label.className = "progress-label";
  // "Deep scan — 3/12 · ~18s left"  (or just "Deep scan…" before totals exist)
  label.textContent =
    t > 0 ? `Deep scan — ${d}/${t} · ${etaFor(remaining)}` : "Deep scan…";
  wrap.appendChild(label);

  const track = document.createElement("div");
  track.className = "progress-track";
  const fill = document.createElement("div");
  fill.className = "progress-fill";
  fill.style.width = pct + "%";
  track.appendChild(fill);
  wrap.appendChild(track);

  root.appendChild(wrap);

  const live = document.createElement("div");
  live.className = "f5-live";
  live.textContent = "F5 detected: ";
  const n = document.createElement("b");
  n.textContent = String(num0(f5detected));
  live.appendChild(n);
  root.appendChild(live);
}

// Pull the live deep-scan fields out of a Summary, defending against missing
// blocks so a malformed reply degrades to zeros.
function progressOf(summary) {
  const counts = (summary && summary.counts) || {};
  const dp = (summary && summary.deepProgress) || null;
  return {
    done: dp ? num0(dp.done) : 0,
    total: dp ? num0(dp.total) : num0(summary && summary.total),
    f5detected: num0(counts.f5detected),
  };
}

// Begin polling the active tab's getSummary while a deep scan runs. Each tick
// updates the progress bar + live count. When the polled summary reports
// scanning===false we finish: stop polling, drop busy, render the final summary.
// `tabId` is captured by the caller. Never throws (sendToTab is guarded).
function startPolling(tabId) {
  stopPolling();
  pollTimer = setInterval(async () => {
    let summary = null;
    try {
      summary = await sendToTab(tabId, { type: "getSummary" });
    } catch (_) {
      summary = null;
    }
    if (!busy) {
      // The awaited deepScanPage reply already finished us; nothing to do.
      stopPolling();
      return;
    }
    if (summary == null) {
      // Content script vanished (navigation, etc). Leave the in-flight view;
      // the awaited reply (or its absence) resolves the final state.
      return;
    }
    if (summary.scanning === false) {
      stopPolling();
      setBusy(false);
      renderSummary(summary);
      return;
    }
    const p = progressOf(summary);
    renderProgress(p.done, p.total, p.f5detected);
  }, 700);
}

// Run rescan/deep-scan against the active tab and refresh the summary. Fast, so
// a brief in-flight working state is enough (no per-image polling needed).
async function runScan(forceBeta) {
  if (busy) return;
  const tab = await getActiveTab();
  if (!isScannable(tab)) {
    renderMessage("Open a normal web page to scan.");
    return;
  }

  const runBeta = forceBeta || !!(SETTINGS && SETTINGS.deepScan);
  setBusy(true, forceBeta ? "Deep scan (β attack, slower)…" : "Rescanning…");

  // A forced deep scan also turns the deepScan toggle on (persist + reflect UI).
  if (forceBeta && !(SETTINGS && SETTINGS.deepScan)) {
    if (SETTINGS) SETTINGS.deepScan = true;
    try {
      await f5SetSettings({ deepScan: true });
    } catch (_) {
      /* ignore */
    }
    const cb = document.querySelector('input[data-key="deepScan"]');
    if (cb) cb.checked = true;
  }

  let reply = null;
  try {
    reply = await sendToTab(tab.id, { type: "rescan", runBeta });
  } catch (_) {
    reply = null;
  }
  setBusy(false);
  if (reply == null) {
    renderMessage("Open a normal web page to scan.");
    return;
  }
  renderSummary(reply);
}

// Run the slow neural deep scan against the active tab. This is the binary-grade
// pipeline (neural ensemble + recompression gate + fused verdict), ~2s/image.
// We enter the in-flight state immediately and poll getSummary for live progress
// rather than sitting frozen on the awaited deepScanPage promise.
async function runNeuralScan() {
  if (busy) return;
  const tab = await getActiveTab();
  if (!isScannable(tab)) {
    renderMessage("Open a normal web page to scan.");
    return;
  }
  const tabId = tab.id;

  // Immediate in-flight feedback: disable buttons + show a 0% progress bar now.
  setBusy(true);
  renderProgress(0, 0, 0);

  // Live progress while the (potentially long) deep scan runs.
  startPolling(tabId);

  let reply = null;
  try {
    reply = await sendToTab(tabId, { type: "deepScanPage" });
  } catch (_) {
    reply = null;
  }

  // The awaited final reply landed. Stop polling and render — but if a poll tick
  // already finished us (busy===false), don't clobber that final render.
  stopPolling();
  if (!busy) return;
  setBusy(false);
  if (reply == null) {
    renderMessage("Open a normal web page to scan.");
    return;
  }
  renderSummary(reply);
}

// Open the gallery for the active tab in a new tab. tabId is captured BEFORE
// chrome.tabs.create, since creating a tab changes which tab is "active".
async function openGallery() {
  const tab = await getActiveTab();
  if (!isScannable(tab)) {
    renderMessage("Open a normal web page to scan.");
    return;
  }
  const tabId = tab.id;
  try {
    const url = chrome.runtime.getURL("gallery.html?tab=" + encodeURIComponent(tabId));
    await chrome.tabs.create({ url });
    window.close();
  } catch (_) {
    /* couldn't open gallery — leave popup as-is */
  }
}

function openSettings() {
  try {
    chrome.runtime.openOptionsPage();
  } catch (_) {
    /* options page unavailable */
  }
}

// ---- wiring ----------------------------------------------------------------

function wire() {
  const rescan = $("rescan");
  if (rescan) rescan.addEventListener("click", () => runScan(false));
  const deep = $("deep");
  if (deep) deep.addEventListener("click", () => runNeuralScan());
  const gallery = $("gallery");
  if (gallery) gallery.addEventListener("click", openGallery);
  const gear = $("gear");
  if (gear) gear.addEventListener("click", openSettings);

  // Never leak the poll interval if the popup is closed mid-scan. The in-page
  // panel keeps progressing on its own; we just tear down our timer.
  try {
    window.addEventListener("unload", stopPolling);
    window.addEventListener("pagehide", stopPolling);
  } catch (_) {
    /* no window event support — nothing to clean up */
  }
}

async function init() {
  wire();

  // 1) Toggles first — these must render even if there's no scannable tab.
  try {
    SETTINGS = await f5GetSettings();
  } catch (_) {
    SETTINGS = null;
  }
  buildToggles(SETTINGS || {});

  // 2) Live summary of the active tab (best-effort).
  const tab = await getActiveTab();
  if (!isScannable(tab)) {
    renderMessage("Open a normal web page to scan.");
    return;
  }
  const summary = await sendToTab(tab.id, { type: "getSummary" });
  if (summary == null) {
    // Content script not present (e.g. page loaded before install).
    renderMessage("Open a normal web page to scan.");
    return;
  }
  renderSummary(summary);
}

init();
