#!/usr/bin/env bash
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
#
# Build BOTH wasm detectors + stage the Go wasm runtime shim for the F5 Scanner
# browser extension (extension/). Load the extension/ dir unpacked in Chrome/Brave.
#
#   f5.wasm        — light path: structural f5.jar/PixelKnot fingerprint + β attack.
#                    Fast (~ms), used for live auto-scan of every image on a page.
#   f5-neural.wasm — full pipeline: the embedded neural ensemble + recompression
#                    gate + fused verdict, identical to the `f5` binary. ~40 MB,
#                    ~1.5-2 s/image; lazy-loaded by the offscreen doc for an
#                    on-demand "deep scan".
set -euo pipefail
cd "$(dirname "$0")/.."

GOOS=js GOARCH=wasm go build -trimpath -o extension/f5.wasm ./cmd/wasm
GOOS=js GOARCH=wasm go build -trimpath -o extension/f5-neural.wasm ./cmd/wasmneural
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" extension/wasm_exec.js

printf 'built extension/f5.wasm (%s) + extension/f5-neural.wasm (%s) + wasm_exec.js\n' \
  "$(du -h extension/f5.wasm | cut -f1)" "$(du -h extension/f5-neural.wasm | cut -f1)"
echo "Load unpacked: chrome://extensions → Developer mode → Load unpacked → select $(pwd)/extension"
