// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"errors"
	"image"
	"image/color"
	"testing"

	"github.com/0verkilll/jpeg"
)

// buildTestImage returns a deterministic RGB image with enough texture that the
// JPEG encoder produces a realistic spread of non-zero AC coefficients.
func buildTestImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r := uint8((x*7 + y*3) % 256)
			g := uint8((x*x + y) % 256)
			b := uint8((x + y*y) % 256)
			img.Set(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image, format jpeg.Format) []byte {
	t.Helper()
	opts := jpeg.DefaultEncoderOptions()
	opts.Quality = 80
	enc, err := jpeg.NewEncoder(format, opts)
	if err != nil {
		t.Fatalf("NewEncoder(%v): %v", format, err)
	}
	data, err := enc.EncodeImage(img)
	if err != nil {
		t.Fatalf("EncodeImage(%v): %v", format, err)
	}
	return data
}

func extractCoeffs(t *testing.T, data []byte) []jpeg.DCTCoefficient {
	t.Helper()
	coeffs, err := jpeg.NewDecoder().Extract(data)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	return coeffs
}

// TestTranscodeProgressiveToBaseline_IsLossless proves the progressive→baseline
// rewrite preserves every quantized DCT coefficient — the property the Fridrich
// attack relies on.
func TestTranscodeProgressiveToBaseline_IsLossless(t *testing.T) {
	img := buildTestImage(128, 128)
	progJPEG := encodeJPEG(t, img, jpeg.FormatProgressiveJPEG)

	if format, err := jpeg.DetectFormat(progJPEG); err != nil || !format.IsProgressive() {
		t.Fatalf("expected a progressive test fixture, got format=%v err=%v", format, err)
	}

	baseline, err := transcodeProgressiveToBaseline(progJPEG)
	if err != nil {
		t.Fatalf("transcodeProgressiveToBaseline: %v", err)
	}

	if format, err := jpeg.DetectFormat(baseline); err != nil || format.IsProgressive() {
		t.Fatalf("transcode output should be baseline, got format=%v err=%v", format, err)
	}

	progCoeffs := extractCoeffs(t, progJPEG)
	baseCoeffs := extractCoeffs(t, baseline)

	if len(progCoeffs) != len(baseCoeffs) {
		t.Fatalf("coefficient count changed: progressive=%d baseline=%d", len(progCoeffs), len(baseCoeffs))
	}
	for i := range progCoeffs {
		if progCoeffs[i] != baseCoeffs[i] {
			t.Fatalf("coefficient %d changed: progressive=%+v baseline=%+v", i, progCoeffs[i], baseCoeffs[i])
		}
	}
}

// TestAnalyze_ProgressiveMatchesBaseline checks that analyzing a progressive
// carrier (which is normalized internally) yields the identical result to
// analyzing its own lossless baseline form fed in directly — i.e. the
// normalization step is transparent to the attack.
func TestAnalyze_ProgressiveMatchesBaseline(t *testing.T) {
	img := buildTestImage(128, 128)
	progJPEG := encodeJPEG(t, img, jpeg.FormatProgressiveJPEG)

	// The baseline reference must carry the SAME coefficients as the
	// progressive carrier; an independently pixel-encoded baseline would
	// pick different quant tables. The lossless transcode is that reference.
	baselineJPEG, err := transcodeProgressiveToBaseline(progJPEG)
	if err != nil {
		t.Fatalf("transcodeProgressiveToBaseline: %v", err)
	}

	baseResult, err := Analyze(baselineJPEG)
	if err != nil {
		t.Fatalf("Analyze(baseline): %v", err)
	}

	progResult, err := Analyze(progJPEG)
	if err != nil {
		t.Fatalf("Analyze(progressive) should succeed with default progressive support: %v", err)
	}

	if baseResult.IsClean != progResult.IsClean {
		t.Errorf("IsClean differs: baseline=%v progressive=%v", baseResult.IsClean, progResult.IsClean)
	}
	if baseResult.Quality != progResult.Quality {
		t.Errorf("Quality differs: baseline=%d progressive=%d", baseResult.Quality, progResult.Quality)
	}
	const eps = 1e-9
	if d := baseResult.Beta - progResult.Beta; d > eps || d < -eps {
		t.Errorf("Beta differs beyond tolerance: baseline=%.12f progressive=%.12f", baseResult.Beta, progResult.Beta)
	}
}

// TestAnalyze_ProgressiveRejectedWhenDisabled confirms the opt-out restores the
// strict baseline-only contract.
func TestAnalyze_ProgressiveRejectedWhenDisabled(t *testing.T) {
	img := buildTestImage(128, 128)
	progJPEG := encodeJPEG(t, img, jpeg.FormatProgressiveJPEG)

	_, err := Analyze(progJPEG, WithProgressiveSupport(false))
	if err == nil {
		t.Fatalf("expected ErrNotBaselineJPEG when progressive support is disabled, got nil")
	}

	var stegErr *Error
	if !errors.As(err, &stegErr) || stegErr.Code != ErrExtractionFailed {
		t.Fatalf("expected *Error{ErrExtractionFailed}, got %T: %v", err, err)
	}
}

// TestDetectF5_ProgressiveAccepted ensures the convenience entry point also
// handles progressive input (it delegates to Analyze with defaults).
func TestDetectF5_ProgressiveAccepted(t *testing.T) {
	img := buildTestImage(128, 128)
	progJPEG := encodeJPEG(t, img, jpeg.FormatProgressiveJPEG)

	if _, _, err := DetectF5(progJPEG); err != nil {
		t.Fatalf("DetectF5(progressive) should succeed: %v", err)
	}
}
