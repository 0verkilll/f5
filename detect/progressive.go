// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

// Progressive-JPEG support for the Fridrich F5 attack.
//
// The attack of Fridrich/Goljan/Hogea (2002) is defined over the quantized DCT
// coefficients of a baseline (SOF0) JPEG: it builds the stego histogram H(·)
// directly from those coefficients and compares it against a cover estimate
// reconstructed by the crop-and-recompress pipeline. Baseline and progressive
// (SOF2) are merely two entropy-coding layouts over the *same* coefficients —
// converting between them is bit-exact in the coefficient domain (this is what
// `jpegtran -optimize` does). Therefore a progressive carrier can be folded
// back to baseline losslessly and analyzed with no change to the result.
//
// This is not academic: platforms such as X/Twitter losslessly repackage an
// uploaded baseline JPEG into progressive form on their "preserve quality"
// path, so an embedded F5 payload survives the round-trip and must remain
// detectable. See the project research note on X passthrough behavior.

import (
	"github.com/0verkilll/jpeg"
	"github.com/0verkilll/logger"
)

// WithProgressiveSupport controls whether a progressive (SOF2) JPEG is
// losslessly transcoded to baseline (SOF0) before analysis.
//
// It is enabled by default. Passing false restores the historical strict
// behavior in which progressive input is rejected with ErrNotBaselineJPEG.
// The transcode preserves every quantized DCT coefficient and the
// quantization tables, so detection on a normalized progressive carrier
// yields the identical β as on the baseline original.
func WithProgressiveSupport(enabled bool) Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil {
			return
		}
		cfg.normalizeProgressive = enabled
	}
}

// normalizeToBaseline returns image data the baseline-only pipeline can consume.
//
// For baseline input (or anything whose format cannot be positively identified
// as progressive) it returns the bytes unchanged, leaving structural
// validation to validateInput. For progressive input it either:
//   - losslessly transcodes to baseline when cfg.normalizeProgressive is true, or
//   - returns ErrNotBaselineJPEG when progressive support is disabled.
func normalizeToBaseline(imageData []byte, cfg *analyzerConfig, callLogger logger.Logger) ([]byte, error) {
	// Too short to carry an SOI; let validateInput produce the precise error.
	if len(imageData) < 2 || imageData[0] != markerFF || imageData[1] != markerSOI {
		return imageData, nil
	}

	format, formatErr := jpeg.DetectFormat(imageData)
	if formatErr != nil || !format.IsProgressive() {
		// Not detectably progressive — pass through untouched.
		return imageData, nil
	}

	if !cfg.normalizeProgressive {
		return nil, ErrNotBaselineJPEG()
	}

	if callLogger != nil {
		callLogger.Debug("progressive JPEG detected; transcoding to baseline", "image_size", len(imageData))
	}

	baseline, transErr := transcodeProgressiveToBaseline(imageData)
	if transErr != nil {
		return nil, ErrProgressiveTranscode(transErr)
	}

	if callLogger != nil {
		callLogger.Debug("progressive→baseline transcode complete", "baseline_size", len(baseline))
	}

	return baseline, nil
}

// transcodeProgressiveToBaseline rewrites a progressive JPEG as a baseline JPEG
// without touching the image data. It reads the quantized DCT coefficients out
// of the progressive entropy stream and re-emits them under SOF0 huffman
// coding, reusing the source quantization tables, dimensions, component count
// and chroma subsampling. The operation is lossless in the coefficient domain
// (the in-Go equivalent of `jpegtran -optimize`).
func transcodeProgressiveToBaseline(imageData []byte) ([]byte, error) {
	dec := jpeg.NewStandardDecoder()

	coeffs, err := dec.ExtractCoefficients(imageData)
	if err != nil {
		return nil, err
	}

	// EncodeCoefficients reuses the metadata captured during extraction
	// (quant tables, subsampling, dimensions) and always writes baseline.
	return dec.EncodeCoefficients(coeffs)
}
