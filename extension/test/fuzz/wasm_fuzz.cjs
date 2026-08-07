// FUZZ TARGET 1 — hostile-byte fuzzing of the two shipped wasm detectors.
//
// Loads extension/f5.wasm (global f5scan) and extension/f5-neural.wasm (global
// f5neural) into Node exactly the way offscreen.js loads them in the browser,
// then throws many thousands of malformed / hostile byte buffers at both and
// asserts, for EVERY input:
//   - the call returns a STRING (never throws, never returns undefined/null),
//   - JSON.parse(result) succeeds,
//   - the parsed object has a string `verdict` and a number `level`
//     (or an `error` field with verdict:"error"),
//   - the call completes without hanging (slow calls > HANG_MS are flagged).
//
// Any failing input is saved to the scratchpad as a repro file. A summary with
// totals and the slowest call is printed and the process exits non-zero on any
// hard failure.
//
// Run: node extension/test/fuzz/wasm_fuzz.cjs

"use strict";

const fs = require("fs");
const path = require("path");

// ---------------------------------------------------------------------------
// Paths
// ---------------------------------------------------------------------------
const EXT_DIR = path.resolve(__dirname, "..", ".."); // .../extension
const WASM_EXEC = path.join(EXT_DIR, "wasm_exec.js");
const F5_WASM = path.join(EXT_DIR, "f5.wasm");
const F5_NEURAL_WASM = path.join(EXT_DIR, "f5-neural.wasm");
const FIX = path.join(EXT_DIR, "test", "fixtures");
const REPRO_DIR = path.join(require("os").tmpdir(), "f5-wasm-fuzz-repros");

// Tunables (overridable by env for quicker local runs).
const SCAN_ITERS = parseInt(process.env.SCAN_ITERS || "6000", 10);
const NEURAL_ITERS = parseInt(process.env.NEURAL_ITERS || "400", 10);
const HANG_MS = 10_000;

// ---------------------------------------------------------------------------
// Deterministic PRNG (mulberry32) so failures are reproducible from the seed.
// ---------------------------------------------------------------------------
let SEED = parseInt(process.env.FUZZ_SEED || "0x1234abcd", 16) >>> 0;
function rng() {
  SEED |= 0;
  SEED = (SEED + 0x6d2b79f5) | 0;
  let t = Math.imul(SEED ^ (SEED >>> 15), 1 | SEED);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
}
function randInt(n) {
  return Math.floor(rng() * n);
}
function pick(arr) {
  return arr[randInt(arr.length)];
}

// ---------------------------------------------------------------------------
// wasm loader — mirrors offscreen.js. Each wasm gets its own Go runtime.
// wasm_exec.js needs globalThis.fs / require / path, which Node provides.
// ---------------------------------------------------------------------------
globalThis.fs = fs;
globalThis.require = require;
globalThis.path = path;
globalThis.TextEncoder = globalThis.TextEncoder || require("util").TextEncoder;
globalThis.TextDecoder = globalThis.TextDecoder || require("util").TextDecoder;
globalThis.performance = globalThis.performance || require("perf_hooks").performance;
if (!globalThis.crypto) {
  // Node <19 lacks a global crypto; define one for wasm_exec's getRandomValues.
  Object.defineProperty(globalThis, "crypto", { value: require("crypto").webcrypto });
}

require(WASM_EXEC); // defines globalThis.Go

async function loadWasm(file, globalName) {
  // Each module sets its own globalThis function; capture it after go.run.
  const go = new Go();
  const bytes = fs.readFileSync(file);
  const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
  // go.run blocks on select{} and never resolves; the registration happens
  // synchronously before the block, so don't await it.
  go.run(instance);
  const fn = globalThis[globalName];
  if (typeof fn !== "function") {
    throw new Error(`${globalName} not registered after loading ${file}`);
  }
  return fn;
}

// ---------------------------------------------------------------------------
// Valid JPEG seeds (mutated heavily below).
// ---------------------------------------------------------------------------
function readIfExists(p) {
  try {
    return fs.readFileSync(p);
  } catch (_) {
    return null;
  }
}
const SEED_JPEGS = [
  readIfExists(path.join(FIX, "f5jar.jpg")),
  readIfExists(path.join(FIX, "clean.jpg")),
  readIfExists(path.join(FIX, "pixelknot.jpg")),
  readIfExists(path.join(FIX, "sub422.jpg")),
  // fall back to detect testdata if fixtures missing
  readIfExists(path.resolve(EXT_DIR, "..", "detect", "testdata", "f5jar-stego.jpg")),
  readIfExists(path.resolve(EXT_DIR, "..", "detect", "testdata", "cover.jpg")),
].filter(Boolean);

if (SEED_JPEGS.length === 0) {
  console.warn("WARNING: no seed JPEGs found; JPEG-mutation generators disabled.");
}

// JPEG marker bytes for segment-targeted corruption.
const MARKERS = {
  DQT: 0xdb,
  DHT: 0xc4,
  SOF0: 0xc0,
  SOF2: 0xc2,
  SOS: 0xda,
  APP0: 0xe0,
  COM: 0xfe,
};

// Find the offset of the segment that starts with FF <marker>. Returns -1.
function findMarker(buf, marker) {
  for (let i = 0; i + 1 < buf.length; i++) {
    if (buf[i] === 0xff && buf[i + 1] === marker) return i;
  }
  return -1;
}

// ---------------------------------------------------------------------------
// Input generators. Each returns a Buffer.
// ---------------------------------------------------------------------------
function genStatic() {
  return pick([
    Buffer.alloc(0),
    Buffer.from([0xff]),
    Buffer.from([0xff, 0xd8]),
    Buffer.from([0xff, 0xd8, 0xff]), // SOI + first marker byte, nothing else
    Buffer.from([0x00, 0x00, 0x00]),
    Buffer.alloc(64, 0x00),
    Buffer.alloc(64, 0xff),
    Buffer.alloc(64, 0x41),
    Buffer.alloc(1024, 0x00),
    Buffer.alloc(1024, 0xff),
    Buffer.from([0xff, 0xd8, 0xff, 0xd9]), // SOI immediately EOI
  ]);
}

function genRandom() {
  const len = pick([1, 2, 3, 7, 16, 100, 1000, 4096, 65536, 1 << 18]);
  const b = Buffer.allocUnsafe(len);
  for (let i = 0; i < len; i++) b[i] = randInt(256);
  return b;
}

function genLarge() {
  // 8-32 MB of noise to probe memory handling.
  const len = (8 + randInt(25)) * 1024 * 1024;
  const b = Buffer.allocUnsafe(len);
  // fill in chunks (cheap-ish)
  for (let i = 0; i < len; i++) b[i] = i & 0xff;
  // sprinkle randomness at the head so it isn't trivially periodic
  for (let i = 0; i < Math.min(len, 4096); i++) b[i] = randInt(256);
  return b;
}

function genSoiEoiWrapper() {
  const mid = randInt(4096);
  const b = Buffer.allocUnsafe(mid + 4);
  b[0] = 0xff;
  b[1] = 0xd8;
  for (let i = 0; i < mid; i++) b[2 + i] = randInt(256);
  b[mid + 2] = 0xff;
  b[mid + 3] = 0xd9;
  return b;
}

// Tiny "valid-ish" JPEG header with absurd dimensions in the SOF.
function genAbsurdHeader() {
  // SOI, APP0/JFIF, SOF0 with huge WxH, SOS, EOI. Intentionally inconsistent.
  const dims = pick([
    [0xff, 0xff, 0xff, 0xff],
    [0xff, 0xff, 0x00, 0x01],
    [0x00, 0x00, 0x00, 0x00],
    [0x7f, 0xff, 0x7f, 0xff],
  ]);
  return Buffer.from([
    0xff, 0xd8, // SOI
    0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46, 0x49, 0x46, 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, // APP0 JFIF
    0xff, 0xc0, 0x00, 0x11, 0x08, dims[0], dims[1], dims[2], dims[3], 0x03,
    0x01, 0x22, 0x00, 0x02, 0x11, 0x01, 0x03, 0x11, 0x01, // SOF0 (3 comp, 4:2:0)
    0xff, 0xda, 0x00, 0x0c, 0x03, 0x01, 0x00, 0x02, 0x11, 0x03, 0x11, 0x00, 0x3f, 0x00, // SOS
    0xff, 0xd9, // EOI
  ]);
}

function mutateJpeg() {
  const src = pick(SEED_JPEGS);
  const b = Buffer.from(src); // copy
  const mode = randInt(8);
  switch (mode) {
    case 0: {
      // truncate at random offset
      return b.subarray(0, 1 + randInt(b.length));
    }
    case 1: {
      // flip N random bytes
      const n = 1 + randInt(64);
      for (let i = 0; i < n; i++) b[randInt(b.length)] ^= 1 << randInt(8);
      return b;
    }
    case 2: {
      // zero a random range
      const start = randInt(b.length);
      const end = Math.min(b.length, start + randInt(2048));
      b.fill(0, start, end);
      return b;
    }
    case 3: {
      // inject random bytes in the middle
      const at = randInt(b.length);
      const inj = Buffer.allocUnsafe(1 + randInt(256));
      for (let i = 0; i < inj.length; i++) inj[i] = randInt(256);
      return Buffer.concat([b.subarray(0, at), inj, b.subarray(at)]);
    }
    case 4: {
      // corrupt the length field of a specific segment, or its body
      const marker = pick(Object.values(MARKERS));
      const off = findMarker(b, marker);
      if (off >= 0 && off + 4 < b.length) {
        // scribble over the segment length + a few body bytes
        const n = 2 + randInt(8);
        for (let i = 0; i < n && off + 2 + i < b.length; i++) {
          b[off + 2 + i] = randInt(256);
        }
      }
      return b;
    }
    case 5: {
      // duplicate the SOS/SOF marker region
      const marker = pick([MARKERS.SOF0, MARKERS.SOS, MARKERS.DHT]);
      const off = findMarker(b, marker);
      if (off >= 0) {
        const chunk = b.subarray(off, Math.min(b.length, off + 64));
        return Buffer.concat([b.subarray(0, off), chunk, b.subarray(off)]);
      }
      return b;
    }
    case 6: {
      // drop a marker segment entirely (cut a window around it)
      const marker = pick([MARKERS.DQT, MARKERS.DHT, MARKERS.SOF0]);
      const off = findMarker(b, marker);
      if (off >= 0) {
        const cut = 4 + randInt(60);
        return Buffer.concat([
          b.subarray(0, off),
          b.subarray(Math.min(b.length, off + cut)),
        ]);
      }
      return b;
    }
    default: {
      // overwrite the SOI so it isn't even a JPEG, but keep body
      b[0] = randInt(256);
      b[1] = randInt(256);
      return b;
    }
  }
}

function generate() {
  // Weighted: mutated JPEGs (if any) and random dominate; large is rare.
  const r = rng();
  if (SEED_JPEGS.length && r < 0.4) return mutateJpeg();
  if (r < 0.6) return genRandom();
  if (r < 0.75) return genStatic();
  if (r < 0.85) return genSoiEoiWrapper();
  if (r < 0.95) return genAbsurdHeader();
  return genLarge();
}

// ---------------------------------------------------------------------------
// Assertion harness over one detector.
// ---------------------------------------------------------------------------
function saveRepro(tag, input, info) {
  try {
    fs.mkdirSync(REPRO_DIR, { recursive: true });
    const base = path.join(REPRO_DIR, `${tag}_${Date.now()}_${randInt(1e6)}`);
    fs.writeFileSync(base + ".bin", input);
    fs.writeFileSync(base + ".txt", JSON.stringify(info, null, 2));
    return base + ".bin";
  } catch (e) {
    return "<failed to save repro: " + e.message + ">";
  }
}

function checkResult(raw, input, tag, failures) {
  // 1) must be a string
  if (typeof raw !== "string") {
    const p = saveRepro(tag + "_nonstring", input, {
      reason: "returned non-string",
      typeofResult: typeof raw,
      len: input.length,
    });
    failures.push({ kind: "non-string-return", repro: p, len: input.length });
    return;
  }
  // 2) must JSON.parse
  let obj;
  try {
    obj = JSON.parse(raw);
  } catch (e) {
    const p = saveRepro(tag + "_nonjson", input, {
      reason: "JSON.parse failed",
      err: e.message,
      raw: raw.slice(0, 500),
      len: input.length,
    });
    failures.push({ kind: "non-json", repro: p, len: input.length });
    return;
  }
  if (obj === null || typeof obj !== "object") {
    const p = saveRepro(tag + "_notobj", input, { reason: "parsed not object", raw: raw.slice(0, 500) });
    failures.push({ kind: "not-object", repro: p, len: input.length });
    return;
  }
  // 3) verdict (string) + level (number), OR error field with verdict:"error"
  const hasErr = typeof obj.error === "string";
  const verdictOk = typeof obj.verdict === "string";
  const levelOk = typeof obj.level === "number" && Number.isFinite(obj.level);
  if (hasErr) {
    if (obj.verdict !== "error") {
      const p = saveRepro(tag + "_errverdict", input, {
        reason: 'error field present but verdict !== "error"',
        obj,
      });
      failures.push({ kind: "error-verdict-mismatch", repro: p, len: input.length });
    }
    return; // a well-formed error object is acceptable
  }
  if (!verdictOk || !levelOk) {
    const p = saveRepro(tag + "_shape", input, {
      reason: "missing/invalid verdict or level",
      verdictType: typeof obj.verdict,
      levelType: typeof obj.level,
      obj,
    });
    failures.push({ kind: "bad-shape", repro: p, len: input.length });
  }
}

function fuzzDetector(fn, tag, iters, opts) {
  const failures = [];
  let throws = 0;
  let slowest = { ms: 0, len: 0, tag };
  const verdicts = Object.create(null);

  for (let i = 0; i < iters; i++) {
    const input = opts && opts.gen ? opts.gen() : generate();
    const u8 = new Uint8Array(input.buffer, input.byteOffset, input.length);
    const args = opts && opts.runBetaToggle ? [u8, (i & 1) === 0] : [u8];

    const t0 = process.hrtime.bigint();
    let raw;
    try {
      raw = fn(...args);
    } catch (e) {
      throws++;
      const p = saveRepro(tag + "_throw", input, {
        reason: "detector threw",
        err: String(e && e.stack ? e.stack : e),
        len: input.length,
      });
      failures.push({ kind: "throw", repro: p, err: String(e), len: input.length });
      continue;
    }
    const ms = Number(process.hrtime.bigint() - t0) / 1e6;
    if (ms > slowest.ms) slowest = { ms, len: input.length, tag };
    if (ms > HANG_MS) {
      const p = saveRepro(tag + "_hang", input, { reason: "slow call", ms, len: input.length });
      failures.push({ kind: "hang", repro: p, ms, len: input.length });
    }
    checkResult(raw, input, tag, failures);
    // tally verdicts for the summary (string results only)
    if (typeof raw === "string") {
      try {
        const v = JSON.parse(raw).verdict;
        if (typeof v === "string") verdicts[v] = (verdicts[v] || 0) + 1;
      } catch (_) {}
    }
    if ((i + 1) % Math.max(1, Math.floor(iters / 10)) === 0) {
      process.stdout.write(`  ${tag}: ${i + 1}/${iters}  (slowest ${slowest.ms.toFixed(1)}ms)\r`);
    }
  }
  process.stdout.write("\n");
  return { failures, throws, slowest, iters, verdicts };
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------
(async () => {
  console.log("Loading f5.wasm ...");
  const f5scan = await loadWasm(F5_WASM, "f5scan");
  console.log("Loading f5-neural.wasm (≈40MB) ...");
  const f5neural = await loadWasm(F5_NEURAL_WASM, "f5neural");
  console.log(`Seeds: ${SEED_JPEGS.length} JPEG(s). Iters: scan=${SCAN_ITERS} neural=${NEURAL_ITERS}\n`);

  // --- f5scan: large corpus, toggling the runBeta arg ---
  console.log("== Fuzzing f5scan ==");
  const scanRes = fuzzDetector(f5scan, "f5scan", SCAN_ITERS, { runBetaToggle: true });

  // --- f5neural: fewer iters, focus on small/malformed (each call is slow) ---
  // Bias the generator away from large buffers; neural on a valid large image
  // is legitimately ~2s, so we keep inputs mostly small & malformed.
  function neuralGen() {
    const r = rng();
    if (SEED_JPEGS.length && r < 0.45) return mutateJpeg();
    if (r < 0.75) return genRandom();
    if (r < 0.9) return genStatic();
    return genAbsurdHeader();
  }
  console.log("== Fuzzing f5neural (slow) ==");
  const neuralRes = fuzzDetector(f5neural, "f5neural", NEURAL_ITERS, { gen: neuralGen });

  // --- report ---
  function report(name, r) {
    console.log(`\n--- ${name} ---`);
    console.log(`  iterations:       ${r.iters}`);
    console.log(`  throws:           ${r.throws}  (MUST be 0)`);
    const byKind = {};
    for (const f of r.failures) byKind[f.kind] = (byKind[f.kind] || 0) + 1;
    console.log(`  failures:         ${r.failures.length}  ${JSON.stringify(byKind)}`);
    console.log(`  slowest call:     ${r.slowest.ms.toFixed(1)} ms (input ${r.slowest.len} bytes)`);
    console.log(`  verdict tally:    ${JSON.stringify(r.verdicts)}`);
    if (r.failures.length) {
      console.log("  REPRO FILES:");
      for (const f of r.failures.slice(0, 20)) {
        console.log(`    [${f.kind}] ${f.repro}`);
      }
    }
    return r.throws === 0 && r.failures.length === 0;
  }

  const okScan = report("f5scan", scanRes);
  const okNeural = report("f5neural", neuralRes);

  const slowestOverall =
    scanRes.slowest.ms > neuralRes.slowest.ms ? scanRes.slowest : neuralRes.slowest;
  console.log("\n========================================");
  console.log(`TARGET 1 RESULT: ${okScan && okNeural ? "PASS" : "FAIL"}`);
  console.log(`  f5scan:   ${okScan ? "PASS" : "FAIL"}`);
  console.log(`  f5neural: ${okNeural ? "PASS" : "FAIL"}`);
  console.log(`  slowest overall: ${slowestOverall.ms.toFixed(1)} ms (${slowestOverall.tag}, ${slowestOverall.len} bytes)`);
  console.log("========================================");

  // Exit. Use process.exit because the Go runtimes keep the event loop alive.
  process.exit(okScan && okNeural ? 0 : 1);
})().catch((e) => {
  console.error("HARNESS ERROR:", e);
  process.exit(2);
});
