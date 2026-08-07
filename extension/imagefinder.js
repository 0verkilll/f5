/*
 * imagefinder.js — F5 Scanner image-discovery + original-resolution module.
 *
 * Content-script-context plain JS (NO ES modules). Exposes a single global:
 *
 *     F5ImageFinder.collect({ minSize, targetOriginals }) -> Candidate[]
 *
 * Candidate = {
 *   id, el, displaySrc, scanUrl, candidates[], width, height,
 *   kind: "img" | "anchor" | "background"
 * }
 *
 * The hard part is original-resolution derivation: news sites / CDNs
 * (NYT, Guardian, WordPress, Cloudinary, imgix, wp.com, cloudfront) show a
 * downscaled thumbnail but the real stego target is the full-res original.
 * We derive better candidates from <a href> wrappers, srcset, lazy-load
 * attributes, and URL query/path upsizing transforms.
 *
 * FROZEN RULE: never throw. Every risky DOM/URL op is wrapped; on error we
 * skip that element and keep going.
 */
(function () {
  "use strict";

  // Hard cap on number of candidate URLs per image (spec).
  var MAX_CANDIDATES = 6;
  // Hard cap on number of returned Candidate objects (spec: "cap candidates at 6").
  var MAX_RESULTS = 6;
  // Don't walk an unbounded DOM hunting for background-image; bail if huge.
  var MAX_ELEMENTS_FOR_BG_SCAN = 4000;

  // Lazy-load attributes, best->worst, that often hold the full-res URL.
  var LAZY_ATTRS = [
    "data-src",
    "data-original",
    "data-hi-res",
    "data-zoom-image",
    "data-large-file",
    "data-full-src",
  ];

  // Resize-style query params to strip to recover the original asset.
  var RESIZE_PARAMS = [
    "w", "width", "h", "height", "resize", "fit",
    "q", "quality", "size", "s",
  ];

  // Path-token replacements that turn a thumb path into its original.
  // Order matters; applied as plain string replacements.
  var PATH_TOKEN_REPLACEMENTS = [
    ["/thumb/", "/"],
    ["/thumbs/", "/"],
    ["/small/", "/large/"],
    ["/medium/", "/large/"],
    ["_thumb", ""],
    ["_small", ""],
    ["-150x150", ""],
    ["-300x200", ""],
  ];

  // ---------------------------------------------------------------------------
  // small helpers — every one is defensive and never throws
  // ---------------------------------------------------------------------------

  function isHttpUrl(u) {
    if (typeof u !== "string" || u.length === 0) return false;
    // Reject obvious non-http schemes early (data:, blob:, javascript:, about:).
    return /^https?:\/\//i.test(u);
  }

  // Resolve a possibly-relative URL against the document and keep only http(s).
  function absolutize(u) {
    if (typeof u !== "string") return "";
    var s = u.trim();
    if (s === "") return "";
    try {
      // base = document.baseURI so srcset/lazy relative paths resolve correctly.
      var abs = new URL(s, document.baseURI).href;
      return isHttpUrl(abs) ? abs : "";
    } catch (e) {
      // Already-absolute strings that URL() somehow chokes on: last resort.
      return isHttpUrl(s) ? s : "";
    }
  }

  function looksLikeImageUrl(u) {
    if (typeof u !== "string") return false;
    // Strip query/hash before checking extension.
    var path = u;
    try {
      var parsed = new URL(u, document.baseURI);
      path = parsed.pathname;
    } catch (e) {
      var qi = u.indexOf("?");
      if (qi >= 0) path = u.slice(0, qi);
    }
    return /\.(jpe?g|png|webp|gif|bmp|avif|tiff?)$/i.test(path);
  }

  // Heuristic: does an <a href> look like it points at an image / lightbox?
  function anchorLooksLikeImage(href) {
    if (!isHttpUrl(href)) return false;
    if (looksLikeImageUrl(href)) return true;
    // Common image-host / CDN hints even without a clean extension.
    return /(\bimages?\b|\bphotos?\b|\bmedia\b|\buploads?\b|\bstatic\b|\bcdn\b|cloudinary|imgix|wp\.com|cloudfront|fbcdn|staticflickr|imgur)/i.test(
      href
    );
  }

  // Append v to arr if it's a usable http(s) url and not already present.
  function pushUnique(arr, v) {
    var abs = absolutize(v);
    if (abs === "") return;
    for (var i = 0; i < arr.length; i++) {
      if (arr[i] === abs) return;
    }
    arr.push(abs);
  }

  // ---------------------------------------------------------------------------
  // srcset parsing — pick the entry with the largest descriptor
  // ---------------------------------------------------------------------------
  // srcset = comma-separated "url descriptor" pairs; descriptor is "<n>w" or "<n>x".
  // We score by descriptor value (w preferred over x since w is absolute px),
  // and return the single best URL. Returns "" on failure.
  function largestFromSrcset(srcset) {
    if (typeof srcset !== "string" || srcset.indexOf(",") === -1 && srcset.trim() === "") {
      return "";
    }
    try {
      var best = "";
      var bestW = -1; // best width descriptor (w) seen
      var bestX = -1; // best density descriptor (x) seen
      // Split on commas, but a URL may contain commas (rare, e.g. data:); we
      // only handle http(s) so commas inside the URL are unlikely. Split safely.
      var parts = srcset.split(",");
      for (var i = 0; i < parts.length; i++) {
        var raw = parts[i].trim();
        if (raw === "") continue;
        // Collapse internal whitespace, then split url + descriptor.
        var tokens = raw.split(/\s+/);
        var url = tokens[0];
        var desc = tokens.length > 1 ? tokens[tokens.length - 1] : "";
        if (!url) continue;
        var wMatch = /^([\d.]+)w$/.exec(desc);
        var xMatch = /^([\d.]+)x$/.exec(desc);
        if (wMatch) {
          var wv = parseFloat(wMatch[1]);
          if (isFinite(wv) && wv > bestW) {
            bestW = wv;
            // a real width descriptor always wins over density-only entries
            best = url;
          }
        } else if (xMatch) {
          var xv = parseFloat(xMatch[1]);
          // Only let x-descriptors win if we haven't found any w-descriptor.
          if (bestW < 0 && isFinite(xv) && xv > bestX) {
            bestX = xv;
            best = url;
          }
        } else if (best === "") {
          // No descriptor (single-candidate srcset): take it if nothing better.
          best = url;
        }
      }
      return best;
    } catch (e) {
      return "";
    }
  }

  // ---------------------------------------------------------------------------
  // URL upsizing transforms — each produces a separate candidate
  // ---------------------------------------------------------------------------

  // Strip known resize query params; return the cleaned URL (or "" if unchanged
  // / unparseable).
  function stripResizeParams(u) {
    try {
      var parsed = new URL(u, document.baseURI);
      var changed = false;
      for (var i = 0; i < RESIZE_PARAMS.length; i++) {
        var key = RESIZE_PARAMS[i];
        if (parsed.searchParams.has(key)) {
          parsed.searchParams.delete(key);
          changed = true;
        }
      }
      if (!changed) return "";
      // URLSearchParams re-encodes; that's fine for fetching.
      return parsed.href;
    } catch (e) {
      return "";
    }
  }

  // Drop a WordPress-style "-1024x768" (generic "-WxH") suffix that sits right
  // before the file extension: foo-1024x768.jpg -> foo.jpg.
  function dropWordpressSizeSuffix(u) {
    try {
      var parsed = new URL(u, document.baseURI);
      var newPath = parsed.pathname.replace(
        /-\d{1,5}x\d{1,5}(\.[a-z0-9]+)$/i,
        "$1"
      );
      if (newPath === parsed.pathname) return "";
      parsed.pathname = newPath;
      return parsed.href;
    } catch (e) {
      // Fallback: operate on the raw string before any ?query.
      var qi = u.indexOf("?");
      var head = qi >= 0 ? u.slice(0, qi) : u;
      var tail = qi >= 0 ? u.slice(qi) : "";
      var replaced = head.replace(/-\d{1,5}x\d{1,5}(\.[a-z0-9]+)$/i, "$1");
      return replaced === head ? "" : replaced + tail;
    }
  }

  // Apply thumb->original path-token replacements. Returns ALL distinct results
  // (each replacement that actually changes the path yields its own candidate),
  // so /thumb/ AND -150x150 in the same URL each get a shot.
  function thumbPathReplacements(u) {
    var out = [];
    var base = "";
    var path = "";
    var rest = ""; // search + hash, preserved
    try {
      var parsed = new URL(u, document.baseURI);
      base = parsed.origin;
      path = parsed.pathname;
      rest = parsed.search + parsed.hash;
    } catch (e) {
      return out;
    }
    for (var i = 0; i < PATH_TOKEN_REPLACEMENTS.length; i++) {
      var from = PATH_TOKEN_REPLACEMENTS[i][0];
      var to = PATH_TOKEN_REPLACEMENTS[i][1];
      if (path.indexOf(from) === -1) continue;
      // Replace every occurrence of this token in the path.
      var newPath = path.split(from).join(to);
      if (newPath !== path) {
        out.push(base + newPath + rest);
      }
    }
    return out;
  }

  // ---------------------------------------------------------------------------
  // candidate list builder
  // ---------------------------------------------------------------------------
  // Build the ordered best->worst candidate URL list for one element.
  // anchorHref may be "" if the element isn't wrapped in an <a>.
  function buildCandidates(el, displaySrc, anchorHref, targetOriginals) {
    var cands = [];

    // When not targeting originals, the contract is simply [displaySrc].
    if (!targetOriginals) {
      pushUnique(cands, displaySrc);
      return cands.slice(0, MAX_CANDIDATES);
    }

    try {
      // 1. parent <a href> if it looks like an image / lightbox.
      if (anchorHref && anchorLooksLikeImage(anchorHref)) {
        pushUnique(cands, anchorHref);
      }

      // 2. largest srcset entry (from <img srcset> or a parent <picture><source>).
      var srcset = "";
      if (el && el.getAttribute) {
        srcset = el.getAttribute("srcset") || "";
      }
      if (srcset === "") {
        srcset = bestPictureSrcset(el);
      }
      if (srcset) {
        var bestSs = largestFromSrcset(srcset);
        if (bestSs) pushUnique(cands, bestSs);
      }

      // 3. lazy-load attributes that frequently hold the original URL.
      if (el && el.getAttribute) {
        for (var i = 0; i < LAZY_ATTRS.length; i++) {
          var v = el.getAttribute(LAZY_ATTRS[i]);
          if (v) pushUnique(cands, v);
        }
        // data-srcset is the lazy twin of srcset; mine its largest entry too.
        var lazySrcset = el.getAttribute("data-srcset");
        if (lazySrcset) {
          var bestLazy = largestFromSrcset(lazySrcset);
          if (bestLazy) pushUnique(cands, bestLazy);
        }
      }

      // 4. URL upsizing transforms applied to the display src. Each transform
      //    that changes something becomes its own candidate (best-effort guesses
      //    at the original asset path the CDN derived the thumbnail from).
      if (isHttpUrl(absolutize(displaySrc))) {
        var absDisplay = absolutize(displaySrc);

        var stripped = stripResizeParams(absDisplay);
        if (stripped) pushUnique(cands, stripped);

        var noSuffix = dropWordpressSizeSuffix(absDisplay);
        if (noSuffix) pushUnique(cands, noSuffix);

        var pathSwaps = thumbPathReplacements(absDisplay);
        for (var j = 0; j < pathSwaps.length; j++) {
          pushUnique(cands, pathSwaps[j]);
        }

        // Combined transform: strip params THEN drop the size suffix, since
        // many WordPress/CDN thumbs carry both (e.g. foo-300x200.jpg?w=300).
        if (stripped) {
          var combo = dropWordpressSizeSuffix(stripped);
          if (combo) pushUnique(cands, combo);
        }
      }

      // 5. finally the display src itself (guaranteed fallback that we know loads).
      pushUnique(cands, displaySrc);
    } catch (e) {
      // On any failure, fall back to whatever we have plus the display src.
      try {
        pushUnique(cands, displaySrc);
      } catch (e2) {
        /* give up on this element silently */
      }
    }

    return cands.slice(0, MAX_CANDIDATES);
  }

  // If el sits inside a <picture>, gather the largest srcset across its <source>
  // children. Returns a srcset string ("" if none) for largestFromSrcset.
  function bestPictureSrcset(el) {
    try {
      if (!el || !el.parentElement) return "";
      var pic = el.closest ? el.closest("picture") : null;
      if (!pic) return "";
      var sources = pic.querySelectorAll ? pic.querySelectorAll("source[srcset]") : [];
      var combined = [];
      for (var i = 0; i < sources.length; i++) {
        var ss = sources[i].getAttribute("srcset");
        if (ss) combined.push(ss);
      }
      return combined.join(", ");
    } catch (e) {
      return "";
    }
  }

  // ---------------------------------------------------------------------------
  // dimension helpers
  // ---------------------------------------------------------------------------

  function imgDimensions(img) {
    var w = 0;
    var h = 0;
    try {
      // naturalWidth is the true pixel size; fall back to rendered box.
      w = img.naturalWidth || img.width || 0;
      h = img.naturalHeight || img.height || 0;
      if ((!w || !h) && img.getBoundingClientRect) {
        var r = img.getBoundingClientRect();
        w = w || Math.round(r.width) || 0;
        h = h || Math.round(r.height) || 0;
      }
    } catch (e) {
      /* leave zeros */
    }
    return { width: w || 0, height: h || 0 };
  }

  function renderedLongestSide(el) {
    try {
      if (el && el.getBoundingClientRect) {
        var r = el.getBoundingClientRect();
        return Math.max(Math.round(r.width) || 0, Math.round(r.height) || 0);
      }
    } catch (e) {
      /* ignore */
    }
    return 0;
  }

  // Find the nearest enclosing <a href> for an element (or "" if none).
  function nearestAnchorHref(el) {
    try {
      if (el && el.closest) {
        var a = el.closest("a[href]");
        if (a) {
          var href = a.getAttribute("href");
          return absolutize(href);
        }
      }
    } catch (e) {
      /* ignore */
    }
    return "";
  }

  // ---------------------------------------------------------------------------
  // background-image extraction
  // ---------------------------------------------------------------------------
  // Pull the first url(...) out of a computed background-image. Returns "" if
  // none / "none". Handles quotes and multiple layered backgrounds.
  function backgroundImageUrl(el) {
    try {
      var cs = window.getComputedStyle(el);
      if (!cs) return "";
      var bg = cs.getPropertyValue("background-image");
      if (!bg || bg === "none") return "";
      // Match the first url("..."), url('...'), or url(...).
      var m = /url\(\s*(['"]?)([^'")]+)\1\s*\)/i.exec(bg);
      if (!m || !m[2]) return "";
      return absolutize(m[2]);
    } catch (e) {
      return "";
    }
  }

  // ---------------------------------------------------------------------------
  // main collect()
  // ---------------------------------------------------------------------------
  function collect(opts) {
    var options = opts || {};
    var minSize =
      typeof options.minSize === "number" && options.minSize >= 0
        ? options.minSize
        : 64;
    var targetOriginals = options.targetOriginals !== false; // default true

    var results = [];
    var seenScanUrls = Object.create(null); // de-dupe by chosen scanUrl
    var idx = 0;

    // Push one finished Candidate, honoring de-dup + result cap.
    function addCandidate(el, displaySrc, candidates, kind, width, height) {
      try {
        if (results.length >= MAX_RESULTS) return;
        if (!candidates || candidates.length === 0) return;
        var scanUrl = candidates[0];
        if (!isHttpUrl(scanUrl)) return;
        if (seenScanUrls[scanUrl]) return; // already scanning this original
        seenScanUrls[scanUrl] = true;
        results.push({
          id: "f5-" + idx,
          el: el,
          displaySrc: displaySrc,
          scanUrl: scanUrl,
          candidates: candidates,
          width: width || 0,
          height: height || 0,
          kind: kind,
        });
        idx++;
      } catch (e) {
        /* skip this element on any failure */
      }
    }

    // --- 1. document.images (covers <img>, including those wrapped in <a>) ---
    try {
      var imgs = document.images || [];
      for (var i = 0; i < imgs.length; i++) {
        try {
          var img = imgs[i];
          if (!img) continue;

          // minSize filter on the longest RENDERED side (icons/spacers out).
          var longest = renderedLongestSide(img);
          // If not rendered yet (0), fall back to natural size so we don't
          // wrongly drop lazy/offscreen images.
          if (longest === 0) {
            longest = Math.max(img.naturalWidth || 0, img.naturalHeight || 0);
          }
          if (longest > 0 && longest < minSize) continue;

          var displaySrc = absolutize(img.currentSrc || img.src || "");
          // No usable display src AND no lazy attrs => nothing to do.
          // (buildCandidates still mines lazy attrs even if displaySrc is "".)
          var anchorHref = nearestAnchorHref(img);
          var cands = buildCandidates(img, displaySrc, anchorHref, targetOriginals);
          if (cands.length === 0) continue;

          var dim = imgDimensions(img);
          // An <a>-wrapped image whose scan target is the anchor's original
          // is reported as kind "anchor"; otherwise "img".
          var kind =
            anchorHref &&
            anchorLooksLikeImage(anchorHref) &&
            cands[0] === anchorHref
              ? "anchor"
              : "img";

          addCandidate(img, displaySrc, cands, kind, dim.width, dim.height);
          if (results.length >= MAX_RESULTS) break;
        } catch (eImg) {
          /* skip this image */
        }
      }
    } catch (eImgs) {
      /* document.images unavailable — keep going */
    }

    // --- 2. <a href> wrappers that point straight at an image but contain no
    //        <img> we already captured (e.g. <a href="full.jpg"><div bg></a>
    //        or text links to images). Only meaningful for targetOriginals. ---
    if (results.length < MAX_RESULTS) {
      try {
        var anchors = document.querySelectorAll("a[href]");
        for (var a = 0; a < anchors.length; a++) {
          if (results.length >= MAX_RESULTS) break;
          try {
            var anc = anchors[a];
            var href = absolutize(anc.getAttribute("href"));
            if (!anchorLooksLikeImage(href)) continue;
            // Skip if this anchor wraps an <img> — already handled above and
            // de-dup by scanUrl would drop it anyway, but this avoids the work.
            if (anc.querySelector && anc.querySelector("img")) continue;
            if (seenScanUrls[href]) continue;

            var longestA = renderedLongestSide(anc);
            // Anchors are often text-sized; only apply minSize when we actually
            // have a rendered box bigger than 0 (don't drop genuine image links).
            if (longestA > 0 && longestA < minSize) continue;

            var candsA = buildCandidates(anc, href, href, targetOriginals);
            if (candsA.length === 0) continue;
            addCandidate(anc, href, candsA, "anchor", 0, 0);
          } catch (eA) {
            /* skip this anchor */
          }
        }
      } catch (eAnchors) {
        /* querySelectorAll failed — keep going */
      }
    }

    // --- 3. elements with a CSS background-image: url(...) ---
    //     Bounded scan: skip entirely if the DOM is huge (perf guard).
    if (results.length < MAX_RESULTS) {
      try {
        var all = document.querySelectorAll("*");
        if (all && all.length <= MAX_ELEMENTS_FOR_BG_SCAN) {
          for (var e = 0; e < all.length; e++) {
            if (results.length >= MAX_RESULTS) break;
            try {
              var node = all[e];
              if (!node || !node.tagName) continue;
              // <img> already covered; skip script/style/etc.
              var tag = node.tagName.toUpperCase();
              if (tag === "IMG" || tag === "SCRIPT" || tag === "STYLE" || tag === "LINK")
                continue;

              var bgUrl = backgroundImageUrl(node);
              if (!bgUrl) continue;

              var longestBg = renderedLongestSide(node);
              if (longestBg > 0 && longestBg < minSize) continue;
              // Require a rendered box at all — purely structural elements with
              // 0x0 background-image are not user-visible images.
              if (longestBg === 0) continue;

              var anchorBg = nearestAnchorHref(node);
              var candsBg = buildCandidates(node, bgUrl, anchorBg, targetOriginals);
              if (candsBg.length === 0) continue;

              var rect = node.getBoundingClientRect
                ? node.getBoundingClientRect()
                : { width: 0, height: 0 };
              addCandidate(
                node,
                bgUrl,
                candsBg,
                "background",
                Math.round(rect.width) || 0,
                Math.round(rect.height) || 0
              );
            } catch (eBg) {
              /* skip this element */
            }
          }
        }
      } catch (eAll) {
        /* querySelectorAll("*") failed — keep going */
      }
    }

    return results;
  }

  // Expose the single global. Defensive: don't clobber if somehow already set.
  try {
    window.F5ImageFinder = { collect: collect };
  } catch (e) {
    /* no window? nothing we can do */
  }
})();
