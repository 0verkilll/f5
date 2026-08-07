// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package gate runs the trained F5 steganalysis CNN models in pure Go (no cgo),
// over the standalone ONNX engine github.com/0verkilll/onnx.
//
// It is the neural complement to the detect package's Fridrich histogram attack
// and JPEG-format signatures: where those are analytic, gate runs a learned
// detector that is far stronger at moderate embed rates (β≥0.1 ⇒ ~90–94% TPR).
// It is a SEPARATE, heavier package on purpose — importing it pulls in the ONNX
// engine and (via gate/embedded) a multi-megabyte model, so the light
// embed/extract/encode/detect paths never compile it.
//
// Single-image inference flow:
//
//   - DetectJPEG takes raw JPEG bytes (progressive inputs are losslessly
//     transcoded to baseline first).
//   - decodeCoeffs + extractGrid produce the 65,536-int16 luma DCT coefficient
//     grid (train/inference parity is guaranteed at the extractor level).
//   - buildInputTensor formats the grid into whichever wire the loaded .onnx
//     declares (flat-int16, one-hot, or multi-stream), encoding the one-hot /
//     stream features Go-side because the engine does not implement
//     OneHot / Round / AvgPool.
//   - engine.Run dispatches the graph; the two trained outputs (logits_detect,
//     beta_raw) are softmaxed to P(stego) and inverted to the F5 modification
//     rate β.
//
// This is the Phase-1 detection pipeline (F5_DETECTED / CLEAN / SKIP). The
// Phase-2 recompression gate (ARTIFACT routing for lossy web re-saves) is not
// yet wired here — see VerdictArtifact.
//
// A Detector is reusable but NOT safe for concurrent use across goroutines;
// construct one per goroutine or guard with a mutex.
package gate
