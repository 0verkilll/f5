// F5 Scanner content script.
//
// Flow per scan:
//   1. F5ImageFinder.collect() → Candidate[] (img/anchor/background elements).
//   2. Send their candidate URL lists to the service worker as {type:"scanUrls"}.
//   3. The SW relays to the offscreen wasm detector and returns per-id verdicts.
//   4. Merge verdicts back onto candidates by id → ImageEntry[] (ALL images).
//   5. Paint gold borders on flagged <img>s and show the bottom-right summary panel.
//   6. Persist the scan to the SW for the gallery.
//
// On-demand NEURAL deep scan ({type:"deepScan"} → NeuralResult[]) layers the
// full binary-grade pipeline (neural ensemble + recompression gate + fused
// verdict) on top of the fast structural pass. It is slow (~2s/image) so it only
// runs when the user explicitly asks for it (panel button / popup / message).
//
// settings.js (globals: F5_DEFAULTS, f5GetSettings, f5SetSettings, f5OnSettingsChanged)
// and imagefinder.js (global: F5ImageFinder) are loaded before this file by the manifest.

(() => {
  "use strict";

  // verdict → human label. FLAGGED = level >= 2. Only these three carry a label.
  const VERDICT_LABEL = {
    f5_fingerprint: "F5 fingerprint",
    partial_fingerprint: "partial fingerprint",
    beta_hit: "β attack hit",
  };

  // State from the most recent scan, kept so the popup can ask for a summary
  // (getSummary) or re-render visuals (applySettings) without re-fetching.
  let lastImages = []; // ImageEntry[] — ALL scanned images
  let lastCounts = emptyCounts();
  let lastCandidates = []; // Candidate[] aligned with lastImages by id (for el lookup)
  let deepScanning = false; // guard against overlapping deep scans
  let deepProgress = null; // {done,total} while a deep scan runs (for popup polling)
  let lastSettings = null; // last settings we rendered with (to detect scan-affecting changes)

  // Settings keys that change WHICH images get scanned (need a fresh scan), vs
  // purely-visual keys that only need a cheap re-render.
  const SCAN_AFFECTING_KEYS = ["minSize", "targetOriginals", "autoScan"];

  // True if any scan-affecting key differs between two settings objects.
  function scanAffectingChanged(prev, next) {
    if (!prev || !next) return false;
    return SCAN_AFFECTING_KEYS.some((k) => prev[k] !== next[k]);
  }

  function emptyCounts() {
    return {
      strong: 0,
      partial: 0,
      clean: 0,
      unreachable: 0,
      total: 0,
      // Neural tallies — only meaningful once a deep scan has merged in.
      f5detected: 0,
      suspected: 0,
      artifact: 0,
    };
  }

  // ---- chrome.* helpers (never throw) --------------------------------------

  // Promise wrapper around sendMessage that swallows lastError / context loss.
  function sendMessage(msg) {
    return new Promise((resolve) => {
      try {
        chrome.runtime.sendMessage(msg, (resp) => {
          // Touch lastError so Chrome doesn't log "unchecked runtime.lastError".
          void chrome.runtime.lastError;
          resolve(resp);
        });
      } catch (_) {
        resolve(undefined);
      }
    });
  }

  // ---- visuals -------------------------------------------------------------

  // Remove every mark this script may have applied so a re-render starts clean.
  function clearMarks() {
    try {
      for (const im of document.querySelectorAll(
        ".f5sc-flag, .f5sc-seen, .f5sc-artifact, .f5sc-suspect, .f5sc-el-flag"
      )) {
        im.classList.remove(
          "f5sc-flag",
          "f5sc-strong",
          "f5sc-partial",
          "f5sc-artifact",
          "f5sc-suspect",
          "f5sc-seen",
          "f5sc-el-flag"
        );
        im.removeAttribute("title");
        if (im.dataset) delete im.dataset.f5verdict;
      }
    } catch (_) {
      /* DOM gone — nothing to clear */
    }
  }

  // Find the <img> element backing an entry: prefer the Candidate.el captured at
  // collect time; fall back to matching by URL for robustness.
  function imgElFor(entry, candidate) {
    if (candidate && candidate.el && candidate.el.tagName === "IMG") return candidate.el;
    try {
      const want = entry.displaySrc;
      for (const im of document.images) {
        if (im.currentSrc === want || im.src === want) return im;
      }
    } catch (_) {
      /* ignore */
    }
    return null;
  }

  // Build the hover title shown on a flagged image. Includes neural detail when
  // a deep scan has populated it.
  function titleFor(entry) {
    // Neural verdicts take precedence in the hover text when present.
    if (entry.neuralVerdict === "F5_DETECTED") {
      let t = "F5 Scanner: F5 detected (neural)";
      if (typeof entry.neuralP === "number") t += `\nneural ${entry.neuralP.toFixed(2)}`;
      if (typeof entry.struct_score === "number") t += ` · struct ${entry.struct_score.toFixed(2)}`;
      if (entry.rationale) t += `\n${entry.rationale}`;
      return t;
    }
    if (entry.neuralVerdict === "SUSPECTED") {
      let t = "F5 Scanner: SUSPECTED (neural flags F5, unconfirmed)";
      if (typeof entry.neuralP === "number") t += `\nneural ${entry.neuralP.toFixed(2)}`;
      if (typeof entry.struct_score === "number") t += ` · struct ${entry.struct_score.toFixed(2)}`;
      if (entry.rationale) t += `\n${entry.rationale}`;
      return t;
    }
    if (entry.neuralVerdict === "ARTIFACT") {
      let t = "F5 Scanner: recompressed (web re-save) — F5 unreliable";
      if (entry.rationale) t += `\n${entry.rationale}`;
      return t;
    }
    if (entry.neuralVerdict === "CLEAN" && entry.level >= 2) {
      const struct =
        typeof entry.struct_score === "number" ? entry.struct_score.toFixed(2) : "—";
      return `F5 Scanner: F5-tool fingerprint, neural: clean\nstruct ${struct}`;
    }

    const label = VERDICT_LABEL[entry.verdict] || entry.verdict;
    const struct =
      typeof entry.struct_score === "number" ? entry.struct_score.toFixed(2) : "—";
    let t = `F5 Scanner: ${label}\nstruct ${struct}`;
    if (entry.subsampling) t += ` · ${entry.subsampling}`;
    if (typeof entry.beta_confidence === "number")
      t += ` · β ${entry.beta_confidence.toFixed(2)}`;
    return t;
  }

  // Apply borders / highlights to the page per current settings.
  function applyVisuals(images, candidates, settings) {
    clearMarks();
    const byId = new Map(candidates.map((c) => [c.id, c]));

    for (const entry of images) {
      const candidate = byId.get(entry.id);
      const im = entry.kind === "img" ? imgElFor(entry, candidate) : null;
      // For non-<img> kinds (anchor/background) the page element to mark is the
      // candidate's own element (P1-1).
      const pageEl = candidate && candidate.el ? candidate.el : null;

      // Coverage view: faint neutral outline on every scanned <img>.
      if (settings.highlightAll && im) im.classList.add("f5sc-seen");

      // Decide the mark from neural verdict (if a deep scan ran on this entry)
      // else fall back to the fast-pass level rules.
      let markClasses = null; // array of classes to add to the <img> mark target
      if (entry.neuralVerdict) {
        if (entry.neuralVerdict === "F5_DETECTED") {
          markClasses = ["f5sc-flag", "f5sc-strong"];
        } else if (entry.neuralVerdict === "SUSPECTED") {
          // Neural flags F5 but no structural fingerprint to confirm — amber,
          // weaker than the gold F5 detection. A real on-page mark.
          markClasses = ["f5sc-flag", "f5sc-suspect"];
        } else if (entry.neuralVerdict === "ARTIFACT") {
          markClasses = ["f5sc-flag", "f5sc-artifact"];
        } else if (entry.neuralVerdict === "CLEAN" && entry.level >= 2) {
          // F5-tool fingerprint, but neural found no payload — keep the gold partial.
          markClasses = ["f5sc-flag", "f5sc-partial"];
        } else {
          markClasses = null; // CLEAN with no structural fingerprint → no mark
        }
      } else if (settings.goldenBorder && entry.level >= 2) {
        // No neural data → keep the existing fast-pass border rules unchanged.
        markClasses = ["f5sc-flag", entry.level === 3 ? "f5sc-strong" : "f5sc-partial"];
      }
      // Note: neural marks are always shown (the user explicitly requested the
      // deep scan), regardless of the goldenBorder toggle.

      if (markClasses) {
        // Mark the <img> when we have one.
        if (im) {
          im.classList.add(...markClasses);
          try {
            im.title = titleFor(entry);
            im.dataset.f5verdict = entry.neuralVerdict || entry.verdict;
          } catch (_) {
            /* read-only DOM — skip metadata */
          }
        }
        // P1-1: for non-<img> kinds, also outline the backing page element so
        // the flagged region is visible. Use an outline-based class that works
        // on any element.
        if (entry.kind !== "img" && pageEl) {
          try {
            pageEl.classList.add("f5sc-el-flag");
            pageEl.title = titleFor(entry);
            pageEl.dataset.f5verdict = entry.neuralVerdict || entry.verdict;
          } catch (_) {
            /* ignore */
          }
        }
      }
    }
  }

  // ---- summary panel -------------------------------------------------------

  function removePanel() {
    try {
      const p = document.getElementById("f5sc-panel");
      if (p) p.remove();
    } catch (_) {
      /* ignore */
    }
  }

  // Scroll the element backing an entry into view (panel row click).
  function scrollToEntry(entry, candidate) {
    try {
      const el =
        (candidate && candidate.el) ||
        imgElFor(entry, candidate);
      if (el && el.scrollIntoView) el.scrollIntoView({ behavior: "smooth", block: "center" });
    } catch (_) {
      /* ignore */
    }
  }

  // True if any entry carries neural data (a deep scan has run).
  function hasNeural(images) {
    for (const e of images) if (e && e.neuralVerdict) return true;
    return false;
  }

  // Severity rank for ordering panel rows. F5_DETECTED is strongest, then fast
  // strong (level 3), then partial/neural-clean-fingerprint, then artifact.
  function rowRank(entry) {
    if (entry.neuralVerdict === "F5_DETECTED") return 5;
    if (entry.neuralVerdict === "SUSPECTED") return 4;
    if (entry.level === 3) return 3;
    if (entry.level === 2) return 2;
    if (entry.neuralVerdict === "ARTIFACT") return 1;
    return 0;
  }

  // Which entries deserve a panel row: fast-flagged OR neural-flagged.
  function panelRows(images) {
    return images.filter(
      (e) =>
        e.level >= 2 ||
        e.neuralVerdict === "F5_DETECTED" ||
        e.neuralVerdict === "SUSPECTED" ||
        e.neuralVerdict === "ARTIFACT"
    );
  }

  // The verdict label shown on a panel row (neural takes precedence).
  function rowVerdictLabel(entry) {
    if (entry.neuralVerdict === "F5_DETECTED") return "F5 detected (neural)";
    if (entry.neuralVerdict === "SUSPECTED") return "suspected F5 (neural, unconfirmed)";
    if (entry.neuralVerdict === "ARTIFACT") return "recompressed — F5 unreliable";
    if (entry.neuralVerdict === "CLEAN" && entry.level >= 2)
      return (VERDICT_LABEL[entry.verdict] || entry.verdict) + " · neural clean";
    return VERDICT_LABEL[entry.verdict] || entry.verdict;
  }

  // Per-row class controlling the accent colour.
  function rowAccentClass(entry) {
    if (entry.neuralVerdict === "F5_DETECTED") return "f5sc-strong";
    if (entry.neuralVerdict === "SUSPECTED") return "f5sc-suspect";
    if (entry.neuralVerdict === "ARTIFACT") return "f5sc-artifact";
    return entry.level === 3 ? "f5sc-strong" : "f5sc-partial";
  }

  // The compact detail line under a panel row.
  function rowDetailText(entry) {
    const parts = [];
    if (typeof entry.neuralP === "number") parts.push("neural " + entry.neuralP.toFixed(2));
    const struct =
      typeof entry.struct_score === "number" ? entry.struct_score.toFixed(2) : null;
    if (struct) parts.push("struct " + struct);
    if (entry.subsampling) parts.push(String(entry.subsampling));
    return parts.length ? parts.join(" · ") : "—";
  }

  // Build the determinate progress bar shown while a deep scan is in flight.
  // progress = {done, total, phase?}. Returns the element.
  function progressBar(progress) {
    const wrap = document.createElement("div");
    wrap.className = "f5sc-progress";

    const label = document.createElement("div");
    label.className = "f5sc-progress-label";
    const phase = progress.phase || "Neural deep scan";
    const remain = Math.max(0, (progress.total || 0) - (progress.done || 0));

    const track = document.createElement("div");
    track.className = "f5sc-bar";
    const fill = document.createElement("div");
    fill.className = "f5sc-bar-fill";

    if (progress.done === 0) {
      // Before the first result lands (incl. the one-time ~38MB model load),
      // show an indeterminate "preparing" bar so it never looks stuck at 0.
      label.textContent = `${phase} — preparing…`;
      track.classList.add("f5sc-bar-indeterminate");
    } else {
      const eta = remain > 0 ? ` · ~${Math.max(1, Math.round(remain * 2))}s left` : "";
      label.textContent = `${phase} — ${progress.done}/${progress.total}${eta}`;
      fill.style.width =
        (progress.total ? Math.round((progress.done / progress.total) * 100) : 0) + "%";
    }

    wrap.appendChild(label);
    track.appendChild(fill);
    wrap.appendChild(track);
    return wrap;
  }

  // Render the bottom-right panel listing flagged images. Shows nothing when there
  // is neither a flagged row nor an in-flight scan. `progress` (optional):
  // {done,total,phase} renders a live progress bar above the (partial) results.
  function showPanel(images, candidates, counts, progress) {
    removePanel();

    const rows = panelRows(images);
    if (!rows.length && !progress) return;

    const byId = new Map(candidates.map((c) => [c.id, c]));
    const neural = hasNeural(images);
    const strong = rows.filter((e) => e.level === 3).length;
    const inFlight = !!progress;

    const panel = document.createElement("div");
    panel.id = "f5sc-panel";

    // Header: title + close button.
    const head = document.createElement("div");
    head.className = "f5sc-head";
    const title = document.createElement("b");
    title.textContent = "F5 Scanner";
    const x = document.createElement("span");
    x.className = "f5sc-x";
    x.title = "dismiss";
    x.textContent = "✕";
    x.addEventListener("click", removePanel);
    head.appendChild(title);
    head.appendChild(x);
    panel.appendChild(head);

    // Live progress bar (deep scan in flight).
    if (inFlight) panel.appendChild(progressBar(progress));

    // Sub line. With neural data, summarise neural + structural; otherwise the
    // classic "N of M flagged · K strong".
    const sub = document.createElement("div");
    sub.className = "f5sc-sub";
    if (neural) {
      const f5d = rows.filter((e) => e.neuralVerdict === "F5_DETECTED").length;
      const suspected = rows.filter((e) => e.neuralVerdict === "SUSPECTED").length;
      const arts = rows.filter((e) => e.neuralVerdict === "ARTIFACT").length;
      const structural = images.filter((e) => e.level >= 2).length;
      const segs = [`${f5d} F5-detected`];
      if (suspected) segs.push(`${suspected} suspected`);
      if (arts) segs.push(`${arts} recompressed`);
      segs.push(`${structural} structural`);
      sub.textContent = segs.join(" · ");
    } else if (inFlight && !rows.length) {
      sub.textContent = "Analysing images…";
    } else {
      sub.textContent =
        `${rows.length} of ${counts.total} JPEGs flagged` +
        (strong ? ` · ${strong} strong` : "");
    }
    panel.appendChild(sub);

    // Scrollable list of flagged rows (strongest / F5-detected first).
    const list = document.createElement("div");
    list.className = "f5sc-list";
    const ordered = rows
      .slice()
      .sort((a, b) => rowRank(b) - rowRank(a) || b.level - a.level);
    for (const entry of ordered) {
      const candidate = byId.get(entry.id);
      const row = document.createElement("div");
      row.className = "f5sc-row " + rowAccentClass(entry);

      const thumb = document.createElement("img");
      thumb.loading = "lazy";
      thumb.src = entry.displaySrc;
      // P3-4: hide the thumbnail if it fails to load (avoid broken-image icon).
      thumb.addEventListener(
        "error",
        () => {
          try {
            thumb.style.display = "none";
          } catch (_) {
            /* ignore */
          }
        },
        { once: true }
      );
      row.appendChild(thumb);

      const meta = document.createElement("div");
      meta.className = "f5sc-meta";
      const v = document.createElement("div");
      v.className = "f5sc-v";
      v.textContent = rowVerdictLabel(entry);
      const d = document.createElement("div");
      d.className = "f5sc-d";
      d.textContent = rowDetailText(entry);
      meta.appendChild(v);
      meta.appendChild(d);
      row.appendChild(meta);

      row.addEventListener("click", () => scrollToEntry(entry, candidate));
      list.appendChild(row);
    }
    panel.appendChild(list);

    // Footer actions: deep scan (neural), open the full gallery, or rescan.
    // Disabled while a scan is in flight.
    const actions = document.createElement("div");
    actions.className = "f5sc-actions";

    const deepBtn = document.createElement("button");
    deepBtn.className = "f5sc-btn f5sc-btn-primary";
    deepBtn.textContent = inFlight ? "Scanning…" : "Deep scan (neural)";
    deepBtn.disabled = inFlight;
    deepBtn.addEventListener("click", () => deepScanPage());

    const galleryBtn = document.createElement("button");
    galleryBtn.className = "f5sc-btn";
    galleryBtn.textContent = "View all";
    galleryBtn.addEventListener("click", () => sendMessage({ type: "openGallery" }));

    const rescanBtn = document.createElement("button");
    rescanBtn.className = "f5sc-btn";
    rescanBtn.textContent = "Rescan";
    rescanBtn.disabled = inFlight;
    rescanBtn.addEventListener("click", async () => {
      const s = await f5GetSettings().catch(() => ({ ...F5_DEFAULTS }));
      scan(!!s.deepScan, { progress: true });
    });

    actions.appendChild(deepBtn);
    actions.appendChild(galleryBtn);
    actions.appendChild(rescanBtn);
    panel.appendChild(actions);

    try {
      document.body.appendChild(panel);
    } catch (_) {
      /* no body yet — skip panel */
    }
  }

  // ---- scan core -----------------------------------------------------------

  // Merge per-id verdict results onto candidates → ImageEntry[] (ALL images).
  // Missing results default to a clean, level-0 entry.
  function buildImages(candidates, results) {
    const byId = new Map();
    for (const r of results || []) if (r && r.id != null) byId.set(r.id, r);

    return candidates.map((c) => {
      const r = byId.get(c.id) || {};
      const verdict = r.verdict || "clean";
      const level = typeof r.level === "number" ? r.level : 0;
      const entry = {
        id: c.id,
        displaySrc: c.displaySrc,
        scanUrl: c.scanUrl,
        width: c.width,
        height: c.height,
        kind: c.kind,
        verdict,
        level,
      };
      // Optional verdict fields — copy through when present.
      if (r.fetchedUrl != null) entry.fetchedUrl = r.fetchedUrl;
      if (r.bytes != null) entry.bytes = r.bytes;
      if (r.struct_score != null) entry.struct_score = r.struct_score;
      if (r.subsampling != null) entry.subsampling = r.subsampling;
      if (r.quality != null) entry.quality = r.quality;
      if (r.beta_detected != null) entry.beta_detected = r.beta_detected;
      if (r.beta_confidence != null) entry.beta_confidence = r.beta_confidence;
      return entry;
    });
  }

  // Tally verdict levels into the counts block. Includes neural tallies derived
  // from any entries that carry a neuralVerdict.
  function computeCounts(images) {
    const counts = emptyCounts();
    counts.total = images.length;
    for (const e of images) {
      if (e.level === 3) counts.strong++;
      else if (e.level === 2) counts.partial++;
      else if (e.verdict === "unreachable" || e.verdict === "error") counts.unreachable++;
      else counts.clean++;

      if (e.neuralVerdict === "F5_DETECTED") counts.f5detected++;
      else if (e.neuralVerdict === "SUSPECTED") counts.suspected++;
      else if (e.neuralVerdict === "ARTIFACT") counts.artifact++;
    }
    return counts;
  }

  // Build the Summary object returned to the popup/options. Includes neural
  // counts and (while a deep scan runs) live progress so the popup can poll
  // getSummary and show a moving bar.
  function buildSummary(images, counts) {
    return {
      url: location.href,
      total: counts.total,
      scored: images.filter((e) => e.verdict !== "clean").length,
      flagged: images.filter(
        (e) =>
          e.level >= 2 ||
          e.neuralVerdict === "F5_DETECTED" ||
          e.neuralVerdict === "SUSPECTED" ||
          e.neuralVerdict === "ARTIFACT"
      ),
      counts,
      scanning: deepScanning,
      deepProgress: deepProgress ? { done: deepProgress.done, total: deepProgress.total } : null,
    };
  }

  // Run a full scan. runBeta toggles the slower β attack in the offscreen
  // detector. opts.progress shows a transient working state (for user-initiated
  // scans; auto-scan stays silent so a clean page doesn't flash a panel).
  async function scan(runBeta, opts) {
    const showProgress = !!(opts && opts.progress);
    try {
      const settings = await f5GetSettings().catch(() => ({ ...F5_DEFAULTS }));
      lastSettings = settings;

      let candidates = [];
      try {
        candidates =
          F5ImageFinder.collect({
            minSize: settings.minSize,
            targetOriginals: settings.targetOriginals,
          }) || [];
      } catch (_) {
        candidates = [];
      }

      lastCandidates = candidates;

      if (!candidates.length) {
        lastImages = [];
        lastCounts = emptyCounts();
        clearMarks();
        removePanel();
        return buildSummary([], lastCounts);
      }

      const items = candidates.map((c) => ({ id: c.id, urls: c.candidates }));
      // Immediate feedback for user-initiated scans: show a working state before
      // results land (the fast pass is quick, but this makes the click feel
      // responsive). Skipped for auto-scan so clean pages don't flash a panel.
      if (showProgress) {
        showPanel(lastImages, candidates, lastCounts, {
          done: 0,
          total: items.length,
          phase: "Scanning",
        });
      }
      const resp = await sendMessage({ type: "scanUrls", items, runBeta: !!runBeta });
      const results = (resp && resp.results) || [];

      const images = buildImages(candidates, results);
      const counts = computeCounts(images);
      lastImages = images;
      lastCounts = counts;

      applyVisuals(images, candidates, settings);
      showPanel(images, candidates, counts);

      // Persist for the gallery (best-effort).
      const record = { url: location.href, ts: Date.now(), counts, images };
      sendMessage({ type: "storeScan", payload: record });

      return buildSummary(images, counts);
    } catch (e) {
      // Never let a scan throw out of an entry point.
      return buildSummary(lastImages, lastCounts);
    }
  }

  // ---- neural deep scan ----------------------------------------------------

  // Merge one neural result onto its image entry. Neural fields take precedence;
  // structural fields are filled only when the fast pass didn't already have them.
  function mergeNeural(entry, r) {
    entry.neural = r.neural || null;
    entry.neuralVerdict = r.verdict;
    entry.neuralLevel = r.level;
    entry.neuralScore = r.score;
    entry.neuralP = r.neural_p;
    entry.rationale = r.rationale;
    if (entry.struct_score == null && r.struct_score != null) entry.struct_score = r.struct_score;
    if (entry.subsampling == null && r.subsampling != null) entry.subsampling = r.subsampling;
    if (entry.quality == null && r.quality != null) entry.quality = r.quality;
    if (entry.fetchedUrl == null && r.fetchedUrl != null) entry.fetchedUrl = r.fetchedUrl;
    if (entry.bytes == null && r.bytes != null) entry.bytes = r.bytes;
  }

  // Run the slow neural pipeline over the page's candidates ONE IMAGE AT A TIME,
  // updating the panel's progress bar and re-marking each image the moment its
  // result lands — so the user sees continuous progress instead of a frozen panel
  // for the ~2s/image the binary-grade pipeline needs. lastImages/lastCounts are
  // updated incrementally so a polling popup also reflects live progress.
  async function deepScanPage() {
    try {
      if (deepScanning) return buildSummary(lastImages, lastCounts);

      const settings = await f5GetSettings().catch(() => ({ ...F5_DEFAULTS }));

      // Need targets — if we have no candidates yet, run a fast scan to populate.
      if (!lastCandidates.length) await scan(!!settings.deepScan);
      if (!lastCandidates.length) return buildSummary(lastImages, lastCounts);

      deepScanning = true;

      const candidates = lastCandidates;
      const items = candidates.map((c) => ({ id: c.id, urls: c.candidates }));
      const total = items.length;
      const byIdEntry = new Map(lastImages.map((e) => [e.id, e]));

      // Initial progress panel (0 / total) so the click registers immediately.
      deepProgress = { done: 0, total };
      showPanel(lastImages, candidates, lastCounts, { done: 0, total });

      let done = 0;
      for (const item of items) {
        if (!deepScanning) break; // cancelled (e.g. a fresh scan started)
        const resp = await sendMessage({ type: "deepScan", items: [item] });
        const results = (resp && resp.results) || [];
        for (const r of results) {
          const entry = byIdEntry.get(r.id);
          if (entry) mergeNeural(entry, r);
        }
        done++;
        deepProgress = { done, total };
        // Incrementally re-tally, re-mark the page, and advance the progress bar.
        lastCounts = computeCounts(lastImages);
        applyVisuals(lastImages, candidates, settings);
        showPanel(lastImages, candidates, lastCounts, { done, total });
      }

      // Final render (no progress bar) + persist for the gallery.
      const counts = computeCounts(lastImages);
      lastCounts = counts;
      applyVisuals(lastImages, candidates, settings);
      showPanel(lastImages, candidates, counts);
      const record = { url: location.href, ts: Date.now(), counts, images: lastImages };
      sendMessage({ type: "storeScan", payload: record });

      return buildSummary(lastImages, counts);
    } catch (_) {
      return buildSummary(lastImages, lastCounts);
    } finally {
      deepScanning = false;
      deepProgress = null;
    }
  }

  // ---- messaging from popup / options --------------------------------------

  chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
    try {
      const type = msg && msg.type;
      if (type === "rescan") {
        scan(!!msg.runBeta, { progress: true })
          .then((s) => sendResponse(s))
          .catch(() => sendResponse(null));
        return true; // async reply
      }
      if (type === "deepScanPage") {
        deepScanPage().then((s) => sendResponse(s)).catch(() => sendResponse(null));
        return true; // async reply
      }
      if (type === "getSummary") {
        sendResponse(buildSummary(lastImages, lastCounts));
        return false;
      }
      if (type === "applySettings") {
        // Re-read settings; if a scan-affecting key (minSize/targetOriginals/
        // autoScan) changed, run a fresh scan rather than re-rendering stale
        // results (P1-2). Otherwise (purely-visual keys) just re-render.
        f5GetSettings()
          .then((settings) => {
            const prev = lastSettings;
            if (scanAffectingChanged(prev, settings)) {
              lastSettings = settings;
              return scan(!!settings.deepScan).then(() => sendResponse({ ok: true }));
            }
            lastSettings = settings;
            if (lastImages.length) {
              applyVisuals(lastImages, lastCandidates, settings);
              showPanel(lastImages, lastCandidates, lastCounts);
            }
            sendResponse({ ok: true });
          })
          .catch(() => {
            try {
              sendResponse({ ok: true });
            } catch (_) {
              /* ignore */
            }
          });
        return true; // async reply
      }
    } catch (_) {
      try {
        sendResponse(null);
      } catch (_2) {
        /* ignore */
      }
    }
    return false; // not ours
  });

  // Live-update visuals when the user toggles options while the page is open.
  // If a scan-affecting setting changed, run a fresh scan (P1-2); otherwise
  // just re-render the existing results.
  f5OnSettingsChanged((changes) => {
    try {
      const changed = changes && typeof changes === "object" ? Object.keys(changes) : [];
      const needsRescan = changed.some((k) => SCAN_AFFECTING_KEYS.indexOf(k) !== -1);

      if (needsRescan) {
        f5GetSettings()
          .then((settings) => {
            lastSettings = settings;
            return scan(!!settings.deepScan);
          })
          .catch(() => {});
        return;
      }

      // Purely-visual change — cheap re-render only.
      if (!lastImages.length) return;
      f5GetSettings()
        .then((settings) => {
          lastSettings = settings;
          applyVisuals(lastImages, lastCandidates, settings);
          showPanel(lastImages, lastCandidates, lastCounts);
        })
        .catch(() => {});
    } catch (_) {
      /* ignore */
    }
  });

  // ---- auto-scan on load ---------------------------------------------------

  async function maybeAutoScan() {
    try {
      const settings = await f5GetSettings().catch(() => ({ ...F5_DEFAULTS }));
      if (settings.autoScan) scan(!!settings.deepScan);
    } catch (_) {
      /* ignore */
    }
  }

  if (document.readyState === "complete") maybeAutoScan();
  else window.addEventListener("load", maybeAutoScan, { once: true });
})();
