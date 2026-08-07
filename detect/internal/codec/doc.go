// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package codec provides the JPEG adapter layer for the steganalysis package.
//
// This package wraps the github.com/0verkilll/jpeg package to implement
// JPEG encoding, decoding, DCT coefficient extraction, and image processing
// operations required by the steganalysis pipeline.
//
// The adapters follow the Adapter Pattern to bridge the jpeg package's concrete
// types with the steganalysis package's interface abstractions, maintaining the
// Dependency Inversion Principle.
//
// Adapters provided:
//   - JPEGCodec: JPEG encoding, decoding, quality detection, and baseline check
//   - CoefficientExtractor: DCT coefficient extraction from JPEG data
//   - ImageProcessor: Color space conversion, cropping, and blur operations
//
// This package also contains dimension validation helpers (overflow checks,
// buffer length validation) used by the adapter methods.
//
// Factory functions:
//   - NewJPEGCodec() creates a JPEGCodec adapter
//   - NewCoefficientExtractor() creates a CoefficientExtractor adapter
//   - NewImageProcessor() creates an ImageProcessor adapter
package codec
