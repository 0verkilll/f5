// Shared settings: defaults + storage helpers. Loaded as a plain (non-module)
// script in every extension context that needs it — content scripts (first in the
// list), popup, options, and gallery — so the same globals exist everywhere.

const F5_DEFAULTS = Object.freeze({
  autoScan: true, // scan every image automatically on page load
  goldenBorder: true, // draw a gold border/glow around flagged images
  highlightAll: false, // faint outline on every scanned image (coverage view)
  deepScan: false, // also run the slower β attack
  targetOriginals: true, // resolve & scan full-res originals (news-site target)
  minSize: 64, // ignore images smaller than this on the longest side
});

// Human-facing copy for the options/popup toggles (single source of truth).
const F5_SETTING_LABELS = Object.freeze({
  autoScan: {
    title: "Auto-scan pages",
    desc: "Scan every image as soon as a page finishes loading.",
  },
  goldenBorder: {
    title: "Golden border",
    desc: "Outline images that carry an F5 fingerprint with a gold border.",
  },
  highlightAll: {
    title: "Show all scanned",
    desc: "Add a faint outline to every image that was checked, not just flagged ones.",
  },
  deepScan: {
    title: "Deep scan (β attack)",
    desc: "Also run the slower statistical β attack. More thorough, noticeably slower.",
  },
  targetOriginals: {
    title: "Target originals",
    desc: "Fetch and scan the full-resolution original (e.g. news-site source image), not the thumbnail.",
  },
});

async function f5GetSettings() {
  try {
    const stored = await chrome.storage.sync.get(F5_DEFAULTS);
    return { ...F5_DEFAULTS, ...stored };
  } catch (_) {
    return { ...F5_DEFAULTS };
  }
}

async function f5SetSettings(patch) {
  try {
    await chrome.storage.sync.set(patch);
  } catch (_) {
    /* storage unavailable — fall back to defaults silently */
  }
}

function f5OnSettingsChanged(cb) {
  try {
    chrome.storage.onChanged.addListener((changes, area) => {
      if (area === "sync") cb(changes);
    });
  } catch (_) {
    /* no storage events available */
  }
}
