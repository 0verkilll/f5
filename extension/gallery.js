// F5 Scanner — gallery page.
//
// Standalone extension tab opened as gallery.html?tab=<tabId>. It reads the
// ScanRecord the service worker stored in chrome.storage.session under
// "scan_<tabId>" and renders every scanned image as a filterable thumbnail grid
// with a click-through detail modal.
//
// ScanRecord shape (frozen contract, produced by content.js):
//   { url, ts, counts:{strong,partial,clean,unreachable,total}, images: ImageEntry[] }
// ImageEntry:
//   { id, displaySrc, scanUrl, fetchedUrl?, width, height, bytes?, kind,
//     verdict, level, struct_score?, subsampling?, quality?,
//     beta_detected?, beta_confidence? }
//
// This page is plain vanilla JS (no modules, no frameworks). It never throws out
// of an event handler and treats every field as possibly-missing.

(() => {
  "use strict";

  // ---- verdict → label + color class --------------------------------------
  // Consistent across the badge, the card accent, and the modal verdict line.
  // "v-strong"=gold, "v-partial"=amber, "v-clean"=green, "v-muted"=grey.
  const VERDICT = {
    f5_fingerprint: { label: "F5 fingerprint", cls: "v-strong" },
    partial_fingerprint: { label: "partial fingerprint", cls: "v-partial" },
    beta_hit: { label: "β attack hit", cls: "v-partial" },
    clean: { label: "clean", cls: "v-clean" },
    ruled_out: { label: "ruled out", cls: "v-muted" },
    unreachable: { label: "unreachable", cls: "v-muted" },
    error: { label: "error", cls: "v-muted" },
  };

  // Filters: id, label, and a predicate over an ImageEntry. FLAGGED = level>=2.
  // The "F5 detected" and "Recompressed" filters key off neural verdicts that a
  // deep scan populates; they simply match nothing until a deep scan has run.
  const FILTERS = [
    { id: "all", label: "All", test: () => true },
    { id: "f5detected", label: "F5 detected", test: (e) => e.neuralVerdict === "F5_DETECTED" },
    { id: "suspected", label: "Suspected", test: (e) => e.neuralVerdict === "SUSPECTED" },
    { id: "artifact", label: "Recompressed", test: (e) => e.neuralVerdict === "ARTIFACT" },
    { id: "flagged", label: "Flagged", test: (e) => num(e.level) >= 2 },
    { id: "strong", label: "Strong", test: (e) => num(e.level) === 3 },
    { id: "partial", label: "Partial", test: (e) => num(e.level) === 2 },
    {
      id: "clean",
      label: "Clean",
      test: (e) => num(e.level) < 2 && e.verdict !== "unreachable" && e.verdict !== "error",
    },
    {
      id: "unreachable",
      label: "Unreachable",
      test: (e) => e.verdict === "unreachable" || e.verdict === "error",
    },
  ];

  // ---- small helpers (defensive about missing data) ------------------------

  const $ = (id) => document.getElementById(id);

  // Coerce to a finite number or fall back (default 0).
  function num(v, fallback = 0) {
    return typeof v === "number" && isFinite(v) ? v : fallback;
  }

  function verdictInfo(entry) {
    return VERDICT[entry && entry.verdict] || { label: entry && entry.verdict ? String(entry.verdict) : "unknown", cls: "v-muted" };
  }

  // Map an entry's flag level to a card/modal accent class. Neural verdicts take
  // precedence over the structural level when a deep scan has populated them.
  function flagClass(entry) {
    if (entry && entry.neuralVerdict === "F5_DETECTED") return "flag-strong";
    if (entry && entry.neuralVerdict === "SUSPECTED") return "flag-suspect";
    if (entry && entry.neuralVerdict === "ARTIFACT") return "flag-artifact";
    const lvl = num(entry.level);
    if (lvl === 3) return "flag-strong";
    if (lvl === 2) return "flag-partial";
    return "";
  }

  // Human file size. bytes is optional.
  function fmtBytes(bytes) {
    if (typeof bytes !== "number" || !isFinite(bytes) || bytes <= 0) return null;
    if (bytes < 1024) return bytes + " B";
    if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KB";
    return (bytes / (1024 * 1024)).toFixed(2) + " MB";
  }

  // Format a struct score (0..1) to 2dp, or null if absent.
  function fmtStruct(v) {
    return typeof v === "number" && isFinite(v) ? v.toFixed(2) : null;
  }

  function fmtDims(entry) {
    const w = num(entry.width);
    const h = num(entry.height);
    if (!w && !h) return null;
    return `${w || "?"}×${h || "?"}`;
  }

  // Format a ms timestamp into a readable local datetime.
  function fmtTs(ts) {
    if (typeof ts !== "number" || !isFinite(ts)) return "";
    try {
      const d = new Date(ts);
      return d.toLocaleString(undefined, {
        year: "numeric",
        month: "short",
        day: "numeric",
        hour: "2-digit",
        minute: "2-digit",
      });
    } catch (_) {
      return "";
    }
  }

  // Create an element with optional class + text. Keeps render code terse and
  // avoids innerHTML (so arbitrary URLs/strings can't inject markup).
  function el(tag, cls, text) {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text != null) n.textContent = text;
    return n;
  }

  function clear(node) {
    while (node && node.firstChild) node.removeChild(node.firstChild);
  }

  // ---- state ---------------------------------------------------------------

  let RECORD = null; // last-loaded ScanRecord (or null)
  let tabId = null;
  const ui = {
    filter: "all",
    sort: "severity",
    query: "",
  };

  // ---- data load -----------------------------------------------------------

  // Read the tab id from the query string.
  function readTabId() {
    try {
      const raw = new URLSearchParams(location.search).get("tab");
      if (raw == null || raw === "") return null;
      const n = parseInt(raw, 10);
      return isFinite(n) ? n : raw; // keep string fallback just in case
    } catch (_) {
      return null;
    }
  }

  // Load the ScanRecord for this tab from session storage. Resolves to the
  // record or null; never rejects.
  function loadRecord() {
    return new Promise((resolve) => {
      if (tabId == null) {
        resolve(null);
        return;
      }
      const key = "scan_" + tabId;
      try {
        chrome.storage.session.get(key, (obj) => {
          // Touch lastError so Chrome doesn't log an unchecked error.
          void chrome.runtime.lastError;
          let rec = null;
          try {
            rec = obj && obj[key];
          } catch (_) {
            rec = null;
          }
          resolve(rec || null);
        });
      } catch (_) {
        resolve(null);
      }
    });
  }

  // ---- header --------------------------------------------------------------

  function renderHeader(rec) {
    const urlEl = $("gx-page-url");
    const tsEl = $("gx-ts");
    const chips = $("gx-chips");
    clear(chips);

    if (!rec) {
      urlEl.textContent = "";
      urlEl.removeAttribute("href");
      tsEl.textContent = "";
      return;
    }

    // Scanned page URL (linked). href only set for http(s).
    const pageUrl = typeof rec.url === "string" ? rec.url : "";
    urlEl.textContent = pageUrl;
    if (/^https?:/i.test(pageUrl)) urlEl.href = pageUrl;
    else urlEl.removeAttribute("href");

    tsEl.textContent = rec.ts ? "scanned " + fmtTs(rec.ts) : "";

    // Summary chips from counts (fall back to recomputing from images).
    const images = rec.images || [];
    const c = rec.counts || computeCounts(images);
    // Neural tallies may be missing from an older stored counts block — derive.
    const neuralOn = recordHasNeural(images);
    const f5detected =
      c.f5detected != null
        ? num(c.f5detected)
        : images.filter((e) => e.neuralVerdict === "F5_DETECTED").length;
    const suspected =
      c.suspected != null
        ? num(c.suspected)
        : images.filter((e) => e.neuralVerdict === "SUSPECTED").length;
    const artifact =
      c.artifact != null
        ? num(c.artifact)
        : images.filter((e) => e.neuralVerdict === "ARTIFACT").length;

    const chipDefs = [
      { cls: "", label: "Total", val: num(c.total, images.length) },
    ];
    // Lead with the authoritative neural chips when a deep scan has run.
    if (neuralOn) {
      chipDefs.push({ cls: "f5detected", label: "F5 detected", val: f5detected });
      chipDefs.push({ cls: "suspected", label: "Suspected", val: suspected });
      chipDefs.push({ cls: "artifact", label: "Recompressed", val: artifact });
    }
    chipDefs.push(
      { cls: "strong", label: "Strong", val: num(c.strong) },
      { cls: "partial", label: "Partial", val: num(c.partial) },
      { cls: "clean", label: "Clean", val: num(c.clean) },
      { cls: "unreachable", label: "Unreachable", val: num(c.unreachable) }
    );
    for (const cd of chipDefs) {
      const chip = el("span", "gx-chip" + (cd.cls ? " " + cd.cls : ""));
      chip.appendChild(el("span", "gx-dot"));
      chip.appendChild(document.createTextNode(cd.label + " "));
      chip.appendChild(el("b", null, String(cd.val)));
      chips.appendChild(chip);
    }
  }

  // Fallback count tally if the record lacks a counts block. Also derives the
  // neural tallies (f5detected / artifact) from any neuralVerdict fields.
  function computeCounts(images) {
    const c = {
      strong: 0,
      partial: 0,
      clean: 0,
      unreachable: 0,
      total: images.length,
      f5detected: 0,
      suspected: 0,
      artifact: 0,
    };
    for (const e of images) {
      const lvl = num(e.level);
      if (lvl === 3) c.strong++;
      else if (lvl === 2) c.partial++;
      else if (e.verdict === "unreachable" || e.verdict === "error") c.unreachable++;
      else c.clean++;

      if (e.neuralVerdict === "F5_DETECTED") c.f5detected++;
      else if (e.neuralVerdict === "SUSPECTED") c.suspected++;
      else if (e.neuralVerdict === "ARTIFACT") c.artifact++;
    }
    return c;
  }

  // True if any image carries neural data (a deep scan has run on this record).
  function recordHasNeural(images) {
    for (const e of images || []) if (e && e.neuralVerdict) return true;
    return false;
  }

  // ---- toolbar (filters + sort + search) -----------------------------------

  function renderToolbar(rec) {
    const bar = $("gx-toolbar");
    const filtersEl = $("gx-filters");
    clear(filtersEl);

    const images = (rec && rec.images) || [];
    if (!images.length) {
      bar.hidden = true;
      return;
    }
    bar.hidden = false;

    // One button per filter, with a live count of matching images.
    for (const f of FILTERS) {
      const n = images.filter(safeTest(f.test)).length;
      const btn = el("button", "gx-filter" + (ui.filter === f.id ? " active" : ""));
      btn.appendChild(document.createTextNode(f.label));
      btn.appendChild(el("span", "gx-count", String(n)));
      btn.addEventListener("click", () => {
        ui.filter = f.id;
        renderToolbar(RECORD); // refresh active state
        renderGrid(RECORD);
      });
      filtersEl.appendChild(btn);
    }

    // Wire sort + search once (idempotent via dataset guard).
    const sortEl = $("gx-sort");
    if (sortEl && !sortEl.dataset.wired) {
      sortEl.dataset.wired = "1";
      sortEl.value = ui.sort;
      sortEl.addEventListener("change", () => {
        ui.sort = sortEl.value;
        renderGrid(RECORD);
      });
    }
    const searchEl = $("gx-search");
    if (searchEl && !searchEl.dataset.wired) {
      searchEl.dataset.wired = "1";
      searchEl.addEventListener("input", () => {
        ui.query = (searchEl.value || "").trim().toLowerCase();
        renderGrid(RECORD);
      });
    }
  }

  // Wrap a filter predicate so a throwing test never breaks rendering.
  function safeTest(test) {
    return (e) => {
      try {
        return !!test(e);
      } catch (_) {
        return false;
      }
    };
  }

  // ---- grid ----------------------------------------------------------------

  // Apply the active filter, URL search, and sort to the image list.
  function visibleImages(rec) {
    let images = ((rec && rec.images) || []).slice();
    const f = FILTERS.find((x) => x.id === ui.filter) || FILTERS[0];
    images = images.filter(safeTest(f.test));

    if (ui.query) {
      images = images.filter((e) => {
        const hay = [e.displaySrc, e.scanUrl, e.fetchedUrl]
          .filter((s) => typeof s === "string")
          .join(" ")
          .toLowerCase();
        return hay.indexOf(ui.query) !== -1;
      });
    }

    // Neural severity rank (F5_DETECTED strongest, ARTIFACT lowest) so deep-scan
    // results float to the top of the severity sort.
    const nrank = (e) =>
      e && e.neuralVerdict === "F5_DETECTED"
        ? 2
        : e && e.neuralVerdict === "SUSPECTED"
        ? 1
        : e && e.neuralVerdict === "ARTIFACT"
        ? -1
        : 0;
    const sorters = {
      severity: (a, b) =>
        nrank(b) - nrank(a) ||
        num(b.level) - num(a.level) ||
        num(b.neuralP) - num(a.neuralP) ||
        num(b.struct_score) - num(a.struct_score),
      size: (a, b) => num(b.bytes) - num(a.bytes),
      dims: (a, b) =>
        num(b.width) * num(b.height) - num(a.width) * num(a.height),
      struct: (a, b) => num(b.struct_score) - num(a.struct_score),
    };
    const cmp = sorters[ui.sort] || sorters.severity;
    try {
      images.sort(cmp);
    } catch (_) {
      /* leave unsorted on error */
    }
    return images;
  }

  function renderGrid(rec) {
    const main = $("gx-main");
    clear(main);

    const allImages = (rec && rec.images) || [];
    if (!rec || !allImages.length) {
      main.appendChild(emptyState(rec));
      return;
    }

    const images = visibleImages(rec);
    if (!images.length) {
      // Filtered to nothing — softer empty state that keeps the toolbar usable.
      const empty = el("div", "gx-empty");
      empty.appendChild(el("div", "gx-empty-icon", "🔍"));
      empty.appendChild(el("h2", null, "No images match this filter"));
      empty.appendChild(
        el("p", null, "Try a different filter or clear the URL search.")
      );
      main.appendChild(empty);
      return;
    }

    const grid = el("div", "gx-grid");
    for (const entry of images) grid.appendChild(card(entry));
    main.appendChild(grid);
  }

  // Build one thumbnail card.
  function card(entry) {
    const v = verdictInfo(entry);
    const cardEl = el("div", "gx-card" + (flagClass(entry) ? " " + flagClass(entry) : ""));

    // Thumbnail box with dark placeholder + lazy image + broken-fallback.
    const thumb = el("div", "gx-thumb");
    const img = document.createElement("img");
    img.loading = "lazy";
    img.alt = "";
    if (typeof entry.displaySrc === "string") img.src = entry.displaySrc;
    img.addEventListener(
      "error",
      () => {
        // Replace a failed image with a small "image unavailable" note.
        try {
          img.remove();
          if (!thumb.querySelector(".gx-broken")) {
            thumb.appendChild(el("div", "gx-broken", "image unavailable"));
          }
        } catch (_) {
          /* ignore */
        }
      },
      { once: true }
    );
    thumb.appendChild(img);

    // Corner verdict badge. Neural verdicts take precedence over the structural
    // one when a deep scan has populated them.
    const badge = neuralBadge(entry) || el("span", "gx-badge " + v.cls, badgeText(entry, v));
    thumb.appendChild(badge);
    cardEl.appendChild(thumb);

    // Meta footer: dimensions + a compact detail line.
    const meta = el("div", "gx-meta");
    meta.appendChild(el("div", "gx-dims", fmtDims(entry) || "—"));
    meta.appendChild(el("div", "gx-detail", detailLine(entry)));
    cardEl.appendChild(meta);

    cardEl.addEventListener("click", () => openModal(entry));
    return cardEl;
  }

  // A neural-precedence badge element, or null when the entry has no relevant
  // neural verdict. F5_DETECTED → gold; ARTIFACT → muted.
  function neuralBadge(entry) {
    if (!entry) return null;
    if (entry.neuralVerdict === "F5_DETECTED")
      return el("span", "gx-badge v-strong", "F5 detected");
    if (entry.neuralVerdict === "SUSPECTED")
      return el("span", "gx-badge gx-badge-suspect", "suspected");
    if (entry.neuralVerdict === "ARTIFACT")
      return el("span", "gx-badge gx-badge-artifact", "recompressed");
    return null;
  }

  // Short badge label. Flagged/clean use the verdict label; unreachable/error
  // collapse to a terse word.
  function badgeText(entry, v) {
    if (entry.verdict === "beta_hit") return "β hit";
    if (entry.verdict === "unreachable") return "unreachable";
    if (entry.verdict === "error") return "error";
    if (entry.verdict === "ruled_out") return "ruled out";
    return v.label;
  }

  // The compact per-card detail line: size · subsampling · struct · β.
  function detailLine(entry) {
    const parts = [];
    if (typeof entry.neuralP === "number" && isFinite(entry.neuralP)) {
      parts.push("neural p_stego " + entry.neuralP.toFixed(2));
    }
    const size = fmtBytes(entry.bytes);
    if (size) parts.push(size);
    if (entry.subsampling) parts.push(String(entry.subsampling));
    const struct = fmtStruct(entry.struct_score);
    if (struct) parts.push("struct " + struct);
    if (typeof entry.beta_confidence === "number" && isFinite(entry.beta_confidence)) {
      parts.push("β " + entry.beta_confidence.toFixed(2));
    }
    return parts.length ? parts.join(" · ") : "no detail";
  }

  // ---- empty state ---------------------------------------------------------

  function emptyState(rec) {
    const empty = el("div", "gx-empty");
    empty.appendChild(el("div", "gx-empty-icon", "🖼️"));

    if (!rec) {
      empty.appendChild(el("h2", null, "No scan found for this tab"));
      empty.appendChild(
        el(
          "p",
          null,
          "Open a normal web page, let F5 Scanner scan it (or click Rescan in the popup), then choose “View all images.” The results for that tab will appear here."
        )
      );
    } else {
      empty.appendChild(el("h2", null, "No images were scanned"));
      empty.appendChild(
        el(
          "p",
          null,
          "This page had no JPEGs above the minimum size, or none could be reached. Try lowering the minimum size in options, then rescan."
        )
      );
    }
    return empty;
  }

  // ---- detail modal --------------------------------------------------------

  function openModal(entry) {
    try {
      const overlay = $("gx-overlay");
      const modal = $("gx-modal");
      const v = verdictInfo(entry);

      // Accent the modal frame to match the card (strong gold / artifact dashed).
      const fc = flagClass(entry);
      modal.className =
        "gx-modal" +
        (fc === "flag-strong"
          ? " flag-strong"
          : fc === "flag-suspect"
          ? " flag-suspect"
          : fc === "flag-artifact"
          ? " flag-artifact"
          : "");

      $("gx-modal-title").textContent = fmtDims(entry)
        ? "Image · " + fmtDims(entry)
        : "Image detail";

      // Larger preview (prefers the displayed image; falls back to a note).
      const preview = $("gx-preview");
      clear(preview);
      const big = document.createElement("img");
      big.alt = "";
      if (typeof entry.displaySrc === "string") big.src = entry.displaySrc;
      big.addEventListener(
        "error",
        () => {
          try {
            big.remove();
            preview.appendChild(el("div", "gx-broken", "preview unavailable (image could not be loaded)"));
          } catch (_) {
            /* ignore */
          }
        },
        { once: true }
      );
      preview.appendChild(big);

      // Fields panel: verdict line + every field.
      const fields = $("gx-fields");
      clear(fields);

      // Verdict line — neural verdict takes precedence in label + colour.
      const nv = neuralVerdictInfo(entry);
      const vl = nv || v;
      const vline = el("div", "gx-verdict-line " + vl.cls);
      vline.appendChild(el("span", "gx-vdot"));
      vline.appendChild(document.createTextNode(vl.label));
      fields.appendChild(vline);

      // Render every contract field, skipping ones that are absent. Long URLs
      // get the mono class for readability.
      addField(fields, "verdict", entry.verdict);
      addField(fields, "level", entry.level);
      addField(fields, "dimensions", fmtDims(entry));
      addField(fields, "file size", fmtBytes(entry.bytes));
      addField(fields, "kind", entry.kind);
      addField(fields, "subsampling", entry.subsampling);
      addField(fields, "quality", entry.quality);
      addField(fields, "struct_score", fmtStruct(entry.struct_score));
      addField(
        fields,
        "beta_detected",
        typeof entry.beta_detected === "boolean" ? String(entry.beta_detected) : undefined
      );
      addField(
        fields,
        "beta_confidence",
        typeof entry.beta_confidence === "number" && isFinite(entry.beta_confidence)
          ? entry.beta_confidence.toFixed(3)
          : undefined
      );
      addField(fields, "bytes", typeof entry.bytes === "number" ? String(entry.bytes) : undefined);
      addField(fields, "id", entry.id, true);
      addField(fields, "displaySrc", entry.displaySrc, true);
      addField(fields, "scanUrl", entry.scanUrl, true);
      addField(fields, "fetchedUrl", entry.fetchedUrl, true);

      // Neural detector section — only when a deep scan populated it.
      renderNeuralSection(fields, entry);

      // Action links: open the original (fetched/scan url) and the displayed image.
      const actions = $("gx-modal-actions");
      clear(actions);
      const original = entry.fetchedUrl || entry.scanUrl;
      actions.appendChild(linkAction("Open original in new tab", original, true));
      actions.appendChild(linkAction("Open displayed image", entry.displaySrc, false));

      overlay.hidden = false;
      // Focus the close affordance so Esc/keyboard work immediately.
      try {
        $("gx-modal-x").focus();
      } catch (_) {
        /* ignore */
      }
    } catch (_) {
      /* never throw out of a click handler */
    }
  }

  // Append a "key: value" row. Skips null/undefined/empty values. mono=true
  // renders the value in a monospace style (for URLs / ids).
  function addField(parent, key, value, mono) {
    if (value == null || value === "") return;
    const row = el("div", "gx-field");
    row.appendChild(el("div", "gx-k", key));
    row.appendChild(el("div", "gx-val" + (mono ? " mono" : ""), String(value)));
    parent.appendChild(row);
  }

  // Build an action button. For http(s) URLs it's a real link (new tab);
  // otherwise a disabled-looking button so we never render a dead/unsafe href.
  function linkAction(label, url, primary) {
    const ok = typeof url === "string" && /^https?:/i.test(url);
    if (ok) {
      const a = document.createElement("a");
      a.className = "gx-action" + (primary ? " primary" : "");
      a.textContent = label;
      a.href = url;
      a.target = "_blank";
      a.rel = "noreferrer";
      return a;
    }
    const btn = el("button", "gx-action", label);
    btn.disabled = true;
    btn.title = "URL unavailable";
    btn.style.opacity = "0.45";
    btn.style.cursor = "default";
    return btn;
  }

  // Neural verdict → label + colour class, or null when there's no neural data.
  // F5_DETECTED = gold (strong), ARTIFACT = muted, CLEAN = green.
  function neuralVerdictInfo(entry) {
    if (!entry || !entry.neuralVerdict) return null;
    switch (entry.neuralVerdict) {
      case "F5_DETECTED":
        return { label: "F5 detected (neural)", cls: "v-strong" };
      case "SUSPECTED":
        return { label: "suspected F5 (neural, unconfirmed)", cls: "v-partial" };
      case "ARTIFACT":
        return { label: "recompressed — F5 unreliable", cls: "v-muted" };
      case "CLEAN":
        return { label: "neural: clean", cls: "v-clean" };
      case "SKIP":
        return { label: "neural: skipped", cls: "v-muted" };
      case "unreachable":
        return { label: "neural: unreachable", cls: "v-muted" };
      case "error":
        return { label: "neural: error", cls: "v-muted" };
      default:
        return { label: "neural: " + String(entry.neuralVerdict), cls: "v-muted" };
    }
  }

  // Render the "Neural detector" detail section into the modal fields panel.
  // No-op when the entry carries no neural data.
  function renderNeuralSection(parent, entry) {
    const n = entry && entry.neural;
    const hasTop =
      entry &&
      (entry.neuralVerdict != null ||
        entry.neuralP != null ||
        entry.neuralScore != null ||
        entry.rationale != null);
    if (!n && !hasTop) return;

    // Section heading.
    const head = el("div", "gx-section-head", "Neural detector");
    parent.appendChild(head);

    // Top-level fused fields.
    addField(parent, "verdict", entry.neuralVerdict);
    addField(
      parent,
      "p_stego",
      typeof entry.neuralP === "number" && isFinite(entry.neuralP)
        ? entry.neuralP.toFixed(3)
        : undefined
    );
    addField(
      parent,
      "score",
      typeof entry.neuralScore === "number" && isFinite(entry.neuralScore)
        ? entry.neuralScore.toFixed(3)
        : undefined
    );

    if (n && typeof n === "object") {
      addField(
        parent,
        "gate_score",
        typeof n.gate_score === "number" && isFinite(n.gate_score)
          ? n.gate_score.toFixed(3)
          : undefined
      );
      addField(parent, "members", n.members != null ? String(n.members) : undefined);
      addField(
        parent,
        "threshold",
        typeof n.threshold === "number" && isFinite(n.threshold)
          ? n.threshold.toFixed(3)
          : undefined
      );

      // Per-model breakdowns.
      renderModelTable(parent, "detect models", n.detect_models, false);
      renderModelTable(parent, "gate models", n.gate_models, true);
    }

    // Rationale text (free-form explanation).
    if (entry.rationale) {
      const r = el("div", "gx-rationale");
      r.appendChild(el("div", "gx-k", "rationale"));
      r.appendChild(el("div", "gx-rationale-text", String(entry.rationale)));
      parent.appendChild(r);
    }
  }

  // Render a list of per-model rows (name · kind · score [· fired] ) under a
  // small sub-heading. Skips silently when the list is empty/missing.
  function renderModelTable(parent, title, models, isGate) {
    if (!Array.isArray(models) || !models.length) return;
    parent.appendChild(el("div", "gx-section-sub", title));
    for (const m of models) {
      if (!m || typeof m !== "object") continue;
      const row = el("div", "gx-field gx-model-row");
      const name = el("div", "gx-k", String(m.name != null ? m.name : "—"));
      row.appendChild(name);

      const parts = [];
      if (m.kind != null) parts.push(String(m.kind));
      if (typeof m.score === "number" && isFinite(m.score)) parts.push(m.score.toFixed(3));
      if (isGate && typeof m.fired === "boolean") parts.push(m.fired ? "fired" : "ok");
      const val = el("div", "gx-val", parts.length ? parts.join(" · ") : "—");
      if (isGate && m.fired === true) val.classList.add("gx-fired");
      row.appendChild(val);
      parent.appendChild(row);
    }
  }

  function closeModal() {
    try {
      $("gx-overlay").hidden = true;
    } catch (_) {
      /* ignore */
    }
  }

  // ---- modal dismissal wiring ----------------------------------------------

  function wireModal() {
    try {
      const overlay = $("gx-overlay");
      $("gx-modal-x").addEventListener("click", closeModal);
      // Click on the backdrop (but not inside the modal) closes.
      overlay.addEventListener("click", (ev) => {
        if (ev.target === overlay) closeModal();
      });
      document.addEventListener("keydown", (ev) => {
        if (ev.key === "Escape" && !overlay.hidden) closeModal();
      });
    } catch (_) {
      /* ignore */
    }
  }

  // ---- full render + boot --------------------------------------------------

  function renderAll(rec) {
    RECORD = rec;
    renderHeader(rec);
    renderToolbar(rec);
    renderGrid(rec);
  }

  async function refresh() {
    const rec = await loadRecord();
    renderAll(rec);
  }

  async function boot() {
    tabId = readTabId();
    wireModal();
    await refresh();

    // Live refresh (nice-to-have): re-read storage when the window regains focus
    // so a rescan performed in the source tab reflects here. Keep filter/sort/UI
    // state across refreshes.
    window.addEventListener("focus", () => {
      refresh().catch(() => {});
    });

    // Also react if the stored record for this tab changes while we're open.
    try {
      if (chrome.storage && chrome.storage.session && chrome.storage.session.onChanged) {
        chrome.storage.session.onChanged.addListener((changes) => {
          try {
            if (changes && changes["scan_" + tabId]) refresh().catch(() => {});
          } catch (_) {
            /* ignore */
          }
        });
      }
    } catch (_) {
      /* storage.session.onChanged may be unavailable — focus refresh covers it */
    }
  }

  // Kick off once the DOM is ready.
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", () => boot().catch(() => {}), { once: true });
  } else {
    boot().catch(() => {});
  }
})();
