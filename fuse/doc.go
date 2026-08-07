// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package fuse is the F5 detection decision layer: it fuses the three detectors
// (the neural ensemble + recompression gate, the Fridrich β attack, and the
// structural f5.jar/PixelKnot fingerprint) into one verdict and likelihood score.
//
// It deliberately holds ZERO heavy dependencies — it takes already-computed
// per-detector signals as plain values (see Signals) and returns a Result. That
// keeps it importable by both the CLI (cmd/f5) and the browser wasm build
// (cmd/wasm) so the two share BYTE-FOR-BYTE identical fusion logic: the same
// weights, thresholds, gates, and §6 soft-struct-override. The wasm detector
// therefore reaches the same verdict the `f5` binary does on the same image.
//
// The constants are the operating point tuned on the f5val corpus (see the
// extensive notes on each); changing one changes both surfaces at once.
package fuse
