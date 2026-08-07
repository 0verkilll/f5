// Options page: renders the settings UI from F5_DEFAULTS / F5_SETTING_LABELS
// (globals provided by settings.js), loads current values via f5GetSettings(),
// and persists each change immediately with f5SetSettings(). Vanilla JS, no
// modules. Every chrome.* access goes through the helpers in settings.js, which
// already swallow storage errors, so this file stays render-first and never
// throws out of a handler.

(function () {
  "use strict";

  // The boolean settings we render as toggles, in display order.
  var BOOL_KEYS = [
    "autoScan",
    "goldenBorder",
    "highlightAll",
    "deepScan",
    "targetOriginals",
  ];

  // minSize slider bounds (px, longest side).
  var MIN_SIZE_MIN = 0;
  var MIN_SIZE_MAX = 256;

  var togglesEl = document.getElementById("toggles");
  var numericEl = document.getElementById("numeric");
  var savedEl = document.getElementById("saved");
  var resetBtn = document.getElementById("reset");

  // Keyed maps of the live controls so external changes can update them.
  var boolInputs = {}; // key -> <input type=checkbox>
  var minSizeRange = null; // <input type=range>
  var minSizeValue = null; // <span> showing the live value

  var savedTimer = null;

  // Briefly flash the "Saved" confirmation next to the actions.
  function flashSaved() {
    try {
      if (!savedEl) return;
      savedEl.classList.add("show");
      if (savedTimer) clearTimeout(savedTimer);
      savedTimer = setTimeout(function () {
        savedEl.classList.remove("show");
      }, 1400);
    } catch (_) {
      /* never throw out of a handler */
    }
  }

  // Persist a single patch, then confirm. f5SetSettings already guards storage.
  function persist(patch) {
    try {
      var p = f5SetSettings(patch);
      if (p && typeof p.then === "function") {
        p.then(flashSaved, function () {
          /* swallow */
        });
      } else {
        flashSaved();
      }
    } catch (_) {
      /* storage unavailable — UI still reflects intent */
    }
  }

  // Build one toggle row for a boolean key.
  function buildToggleRow(key) {
    var labels = (typeof F5_SETTING_LABELS !== "undefined" &&
      F5_SETTING_LABELS[key]) || { title: key, desc: "" };

    var row = document.createElement("div");
    row.className = "row";

    var meta = document.createElement("div");
    meta.className = "meta";

    var title = document.createElement("div");
    title.className = "title";
    title.textContent = labels.title || key;

    var desc = document.createElement("div");
    desc.className = "desc";
    desc.textContent = labels.desc || "";

    meta.appendChild(title);
    if (labels.desc) meta.appendChild(desc);

    var sw = document.createElement("label");
    sw.className = "switch";

    var input = document.createElement("input");
    input.type = "checkbox";
    input.setAttribute("aria-label", labels.title || key);

    var track = document.createElement("span");
    track.className = "track";
    var thumb = document.createElement("span");
    thumb.className = "thumb";
    track.appendChild(thumb);

    input.addEventListener("change", function () {
      try {
        var patch = {};
        patch[key] = !!input.checked;
        persist(patch);
      } catch (_) {
        /* swallow */
      }
    });

    sw.appendChild(input);
    sw.appendChild(track);

    row.appendChild(meta);
    row.appendChild(sw);

    boolInputs[key] = input;
    return row;
  }

  // Build the minSize numeric (range slider) control.
  function buildMinSizeRow() {
    numericEl.innerHTML = "";

    var heading = document.createElement("p");
    heading.className = "section-title";
    heading.textContent = "Size filter";
    numericEl.appendChild(heading);

    var row = document.createElement("div");
    row.className = "range-row";

    var meta = document.createElement("div");
    meta.className = "meta";

    var title = document.createElement("div");
    title.className = "title";
    title.textContent = "Minimum image size";

    var desc = document.createElement("div");
    desc.className = "desc";
    desc.textContent = "Ignore images smaller than this (px, longest side).";

    meta.appendChild(title);
    meta.appendChild(desc);

    var control = document.createElement("div");
    control.className = "control";

    var range = document.createElement("input");
    range.type = "range";
    range.min = String(MIN_SIZE_MIN);
    range.max = String(MIN_SIZE_MAX);
    range.step = "1";
    range.setAttribute("aria-label", "Minimum image size in pixels");

    var value = document.createElement("span");
    value.className = "value";

    function renderValue(n) {
      value.innerHTML = "";
      value.appendChild(document.createTextNode(String(n)));
      var unit = document.createElement("span");
      unit.className = "unit";
      unit.textContent = "px";
      value.appendChild(unit);
    }
    renderValue(0);

    // Live label while dragging (no write per pixel)...
    range.addEventListener("input", function () {
      try {
        renderValue(parseInt(range.value, 10) || 0);
      } catch (_) {
        /* swallow */
      }
    });
    // ...persist once the value settles.
    range.addEventListener("change", function () {
      try {
        var n = parseInt(range.value, 10);
        if (isNaN(n)) n = F5_DEFAULTS.minSize;
        persist({ minSize: n });
      } catch (_) {
        /* swallow */
      }
    });

    control.appendChild(range);
    control.appendChild(value);

    row.appendChild(meta);
    row.appendChild(control);
    numericEl.appendChild(row);

    minSizeRange = range;
    minSizeValue = value;
    minSizeValue.__render = renderValue;
  }

  // Apply a settings object to all controls (no writes).
  function applyToControls(s) {
    try {
      for (var i = 0; i < BOOL_KEYS.length; i++) {
        var key = BOOL_KEYS[i];
        if (boolInputs[key]) boolInputs[key].checked = !!s[key];
      }
      if (minSizeRange && minSizeValue) {
        var n = typeof s.minSize === "number" ? s.minSize : F5_DEFAULTS.minSize;
        if (n < MIN_SIZE_MIN) n = MIN_SIZE_MIN;
        if (n > MIN_SIZE_MAX) n = MIN_SIZE_MAX;
        minSizeRange.value = String(n);
        if (minSizeValue.__render) minSizeValue.__render(n);
      }
    } catch (_) {
      /* swallow */
    }
  }

  // Build the static UI from the frozen definitions, then hydrate from storage.
  function build() {
    try {
      togglesEl.innerHTML = "";
      for (var i = 0; i < BOOL_KEYS.length; i++) {
        togglesEl.appendChild(buildToggleRow(BOOL_KEYS[i]));
      }
      buildMinSizeRow();
    } catch (_) {
      /* if construction fails we still have whatever rendered */
    }

    // Hydrate. f5GetSettings already falls back to defaults on storage error.
    try {
      var p = f5GetSettings();
      if (p && typeof p.then === "function") {
        p.then(applyToControls, function () {
          applyToControls(F5_DEFAULTS);
        });
      } else {
        applyToControls(F5_DEFAULTS);
      }
    } catch (_) {
      applyToControls(F5_DEFAULTS);
    }
  }

  // Reset: write defaults back, then refresh controls + confirm.
  function onReset() {
    try {
      var patch = {};
      // Send the full default set as a flat patch.
      for (var k in F5_DEFAULTS) {
        if (Object.prototype.hasOwnProperty.call(F5_DEFAULTS, k)) {
          patch[k] = F5_DEFAULTS[k];
        }
      }
      persist(patch);
      applyToControls(F5_DEFAULTS);
    } catch (_) {
      /* swallow */
    }
  }

  // Keep controls in sync if settings change elsewhere (e.g. the popup).
  function watchExternal() {
    try {
      f5OnSettingsChanged(function (changes) {
        try {
          if (!changes) return;
          // Map storage change records to a plain value object.
          var patch = {};
          for (var key in changes) {
            if (Object.prototype.hasOwnProperty.call(changes, key)) {
              patch[key] =
                changes[key] && "newValue" in changes[key]
                  ? changes[key].newValue
                  : F5_DEFAULTS[key];
            }
          }
          // Merge over current defaults so partial change sets still apply
          // cleanly to the relevant controls.
          applyToControls(Object.assign({}, F5_DEFAULTS, patch));
        } catch (_) {
          /* swallow */
        }
      });
    } catch (_) {
      /* no storage events available */
    }
  }

  function init() {
    if (resetBtn) resetBtn.addEventListener("click", onReset);
    build();
    watchExternal();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
