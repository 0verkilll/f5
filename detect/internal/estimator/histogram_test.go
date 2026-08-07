// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator_test

import (
	"errors"
	"testing"

	"github.com/0verkilll/f5/detect/internal/estimator"
)

// =============================================================================
// Tests: CountNonZeroACCoefficients
// =============================================================================

func TestCountNonZeroACCoefficients_Basic(t *testing.T) {
	t.Parallel()

	coeffs := []estimator.DCTCoefficient{
		// DC coefficient at (0,0) - should be skipped (any component)
		{Row: 0, Col: 0, Component: 0, Value: 100},
		// Luminance AC coefficients
		{Row: 1, Col: 2, Component: 0, Value: 5},  // counted, non-zero
		{Row: 2, Col: 1, Component: 0, Value: -1}, // counted, non-zero, |value|=1
		{Row: 2, Col: 2, Component: 0, Value: 0},  // NOT counted (zero)
		{Row: 1, Col: 0, Component: 0, Value: 1},  // counted, non-zero, |value|=1
		{Row: 0, Col: 1, Component: 0, Value: -3}, // counted, non-zero
		// Chrominance AC coefficients — F5 embeds across ALL channels, so
		// global P/h(1) counts include Cb and Cr. (Per-mode β histograms
		// stay luminance-only via BuildModeHistogram, but that's a
		// different code path.)
		{Row: 1, Col: 2, Component: 1, Value: 5},  // counted, Cb non-zero
		{Row: 2, Col: 1, Component: 2, Value: -1}, // counted, Cr non-zero, |value|=1
	}

	totalNonZero, totalAbsH1 := estimator.CountNonZeroACCoefficients(coeffs)

	// 4 luminance + 2 chrominance non-zero AC = 6
	if totalNonZero != 6 {
		t.Errorf("totalNonZero = %d, expected 6", totalNonZero)
	}

	// 2 luminance |val|=1 + 1 chrominance |val|=1 = 3
	if totalAbsH1 != 3 {
		t.Errorf("totalAbsH1 = %d, expected 3", totalAbsH1)
	}
}

func TestCountNonZeroACCoefficients_Empty(t *testing.T) {
	t.Parallel()

	totalNonZero, totalAbsH1 := estimator.CountNonZeroACCoefficients(nil)
	if totalNonZero != 0 {
		t.Errorf("totalNonZero = %d, expected 0", totalNonZero)
	}
	if totalAbsH1 != 0 {
		t.Errorf("totalAbsH1 = %d, expected 0", totalAbsH1)
	}
}

func TestCountNonZeroACCoefficients_OnlyDC(t *testing.T) {
	t.Parallel()

	coeffs := []estimator.DCTCoefficient{
		{Row: 0, Col: 0, Component: 0, Value: 100},
		{Row: 0, Col: 0, Component: 0, Value: -50},
	}

	totalNonZero, totalAbsH1 := estimator.CountNonZeroACCoefficients(coeffs)
	if totalNonZero != 0 {
		t.Errorf("totalNonZero = %d, expected 0", totalNonZero)
	}
	if totalAbsH1 != 0 {
		t.Errorf("totalAbsH1 = %d, expected 0", totalAbsH1)
	}
}

// =============================================================================
// Tests: BuildModeHistogram
// =============================================================================

func TestBuildModeHistogram(t *testing.T) {
	t.Parallel()

	coeffs := []estimator.DCTCoefficient{
		{Row: 1, Col: 2, Component: 0, Value: 1},
		{Row: 1, Col: 2, Component: 0, Value: -1},
		{Row: 1, Col: 2, Component: 0, Value: 0},
		{Row: 1, Col: 2, Component: 0, Value: 3},
		{Row: 1, Col: 2, Component: 0, Value: -6}, // outside CoeffRangeMin/Max
		{Row: 1, Col: 2, Component: 1, Value: 2},  // wrong component
		{Row: 2, Col: 1, Component: 0, Value: 2},  // wrong mode
	}

	hist := estimator.BuildModeHistogram(coeffs, 1, 2)

	if hist.FrequencyBand != 10 {
		t.Errorf("expected FrequencyBand=10, got %d", hist.FrequencyBand)
	}
	if hist.Component != 0 {
		t.Errorf("expected Component=0, got %d", hist.Component)
	}
	if hist.Counts[1] != 1 {
		t.Errorf("expected Counts[1]=1, got %d", hist.Counts[1])
	}
	if hist.Counts[-1] != 1 {
		t.Errorf("expected Counts[-1]=1, got %d", hist.Counts[-1])
	}
	if hist.Counts[0] != 1 {
		t.Errorf("expected Counts[0]=1, got %d", hist.Counts[0])
	}
	if hist.Counts[3] != 1 {
		t.Errorf("expected Counts[3]=1, got %d", hist.Counts[3])
	}
	// Value -6 should be excluded (outside range [-5, 5])
	if hist.Counts[-6] != 0 {
		t.Errorf("expected Counts[-6]=0, got %d", hist.Counts[-6])
	}
}

func TestBuildModeHistogram_Empty(t *testing.T) {
	t.Parallel()

	hist := estimator.BuildModeHistogram(nil, 1, 2)
	if len(hist.Counts) != 0 {
		t.Errorf("expected empty counts, got %d entries", len(hist.Counts))
	}
	if hist.FrequencyBand != 10 {
		t.Errorf("expected FrequencyBand=10, got %d", hist.FrequencyBand)
	}
}

// =============================================================================
// Tests: BuildHistograms
// =============================================================================

func TestBuildHistograms(t *testing.T) {
	t.Parallel()

	coeffs := []estimator.DCTCoefficient{
		{Row: 1, Col: 2, Component: 0, Value: 1},
		{Row: 2, Col: 1, Component: 0, Value: 2},
		{Row: 2, Col: 2, Component: 0, Value: 3},
	}

	hists := estimator.BuildHistograms(coeffs, 100, 100)

	if len(hists) != 3 {
		t.Fatalf("expected 3 histograms, got %d", len(hists))
	}

	// Verify frequency bands match the Fridrich paper's low-frequency modes
	// (1,2), (2,1), (2,2) — 0-indexed array positions (0,1), (1,0), (1,1).
	expectedBands := []int{1, 8, 9}
	for i, expected := range expectedBands {
		if hists[i].FrequencyBand != expected {
			t.Errorf("histogram[%d] FrequencyBand=%d, expected %d",
				i, hists[i].FrequencyBand, expected)
		}
	}
}

func TestBuildHistograms_Empty(t *testing.T) {
	t.Parallel()

	hists := estimator.BuildHistograms(nil, 0, 0)
	if len(hists) != 3 {
		t.Fatalf("expected 3 histograms even for empty coefficients, got %d", len(hists))
	}
}

// =============================================================================
// Tests: PipelineError
// =============================================================================

func TestPipelineError_Error(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      estimator.PipelineError
		contains string
	}{
		{
			name:     "with_cause",
			err:      estimator.PipelineError{Step: "decode", Cause: errors.New("bad data")},
			contains: "decode",
		},
		{
			name:     "without_cause",
			err:      estimator.PipelineError{Step: "crop"},
			contains: "crop",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			msg := tc.err.Error()
			if msg == "" {
				t.Error("expected non-empty error message")
			}
		})
	}
}

func TestPipelineError_Unwrap(t *testing.T) {
	t.Parallel()

	cause := errors.New("root cause")
	pe := &estimator.PipelineError{Step: "test", Cause: cause}

	if !errors.Is(pe, cause) {
		t.Errorf("Unwrap() = %v, want %v", pe.Unwrap(), cause)
	}

	pe2 := &estimator.PipelineError{Step: "test"}
	if pe2.Unwrap() != nil {
		t.Errorf("Unwrap() = %v, want nil", pe2.Unwrap())
	}
}

// =============================================================================
// Tests: EstimateCoverHistogram
// =============================================================================

// successMockJPEGCodec is a mock that provides a successful decode/encode path
// for testing the full EstimateCoverHistogram pipeline.
type successMockJPEGCodec struct {
	quality int
}

func (m *successMockJPEGCodec) Decode(_ []byte) (pixels []byte, width, height int, err error) {
	return make([]byte, 16*16*3), 16, 16, nil
}

func (m *successMockJPEGCodec) Encode(_ []byte, _, _, _ int) ([]byte, error) {
	return []byte("encoded-jpeg"), nil
}

func (m *successMockJPEGCodec) QualityFactor() int {
	if m.quality == 0 {
		return 75
	}
	return m.quality
}

func (m *successMockJPEGCodec) IsBaseline() bool { return true }

// successMockImageProcessor is a mock that provides successful image processing.
type successMockImageProcessor struct{}

func (m *successMockImageProcessor) ConvertToYCbCr(pixels []byte, _, _ int) ([]byte, error) {
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

func (m *successMockImageProcessor) ConvertToRGB(pixels []byte, _, _ int) ([]byte, error) {
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

func (m *successMockImageProcessor) CropImage(pixels []byte, w, h, ch, crop int) (cropped []byte, newWidth, newHeight int, err error) {
	// Mirror the production CropImage semantics (Fridrich §3.2 top-left-only).
	newW := w - crop
	newH := h - crop
	if newW <= 0 || newH <= 0 {
		return nil, 0, 0, errors.New("crop too large")
	}
	return make([]byte, newW*newH*ch), newW, newH, nil
}

func (m *successMockImageProcessor) ApplyBlur(pixels []byte, _, _, _ int, _ float64) ([]byte, error) {
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

// successMockCoefficientExtractor returns mock coefficients for all modes.
type successMockCoefficientExtractor struct{}

func (m *successMockCoefficientExtractor) Extract(_ []byte) ([]estimator.DCTCoefficient, error) {
	coeffs := []estimator.DCTCoefficient{
		{Row: 1, Col: 2, Component: 0, Value: 1},
		{Row: 1, Col: 2, Component: 0, Value: -1},
		{Row: 2, Col: 1, Component: 0, Value: 2},
		{Row: 2, Col: 1, Component: 0, Value: -2},
		{Row: 2, Col: 2, Component: 0, Value: 1},
		{Row: 2, Col: 2, Component: 0, Value: -1},
		// Some AC coefficients for counting
		{Row: 3, Col: 3, Component: 0, Value: 1},
		{Row: 4, Col: 4, Component: 0, Value: -1},
		{Row: 5, Col: 5, Component: 0, Value: 3},
	}
	return coeffs, nil
}

func TestEstimateCoverHistogram_Success(t *testing.T) {
	t.Parallel()

	est := estimator.NewHistogramEstimator(
		&successMockJPEGCodec{},
		&successMockImageProcessor{},
		&successMockCoefficientExtractor{},
	)

	stegoHists, coverHists, quality, coverTotalP, coverTotalAbsH1, err := est.EstimateCoverHistogram([]byte("stego"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(stegoHists) != 3 {
		t.Errorf("expected 3 stego histograms, got %d", len(stegoHists))
	}
	if len(coverHists) != 3 {
		t.Errorf("expected 3 cover histograms, got %d", len(coverHists))
	}
	if quality != 75 {
		t.Errorf("expected quality=75, got %d", quality)
	}
	if coverTotalP < 0 {
		t.Errorf("coverTotalP should be non-negative, got %d", coverTotalP)
	}
	if coverTotalAbsH1 < 0 {
		t.Errorf("coverTotalAbsH1 should be non-negative, got %d", coverTotalAbsH1)
	}
}

func TestEstimateCoverHistogram_ExtractStegoCoeffError(t *testing.T) {
	t.Parallel()

	est := estimator.NewHistogramEstimator(
		&successMockJPEGCodec{},
		&successMockImageProcessor{},
		&fuzzMockCoefficientExtractor{},
	)

	_, _, _, _, _, err := est.EstimateCoverHistogram([]byte("stego"))
	if err == nil {
		t.Fatal("expected error for extract failure")
	}
	var pe *estimator.PipelineError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PipelineError, got %T", err)
	}
	if pe.Step != "extract_stego_coefficients" {
		t.Errorf("expected step 'extract_stego_coefficients', got %q", pe.Step)
	}
}

func TestEstimateCoverHistogram_DecodeError(t *testing.T) {
	t.Parallel()

	est := estimator.NewHistogramEstimator(
		&fuzzMockJPEGCodec{},
		&successMockImageProcessor{},
		&successMockCoefficientExtractor{},
	)

	_, _, _, _, _, err := est.EstimateCoverHistogram([]byte("stego"))
	if err == nil {
		t.Fatal("expected error for decode failure")
	}
	var pe *estimator.PipelineError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PipelineError, got %T", err)
	}
	if pe.Step != "decode_stego_image" {
		t.Errorf("expected step 'decode_stego_image', got %q", pe.Step)
	}
}

func TestEstimateCoverHistogram_ConvertToYCbCrError(t *testing.T) {
	t.Parallel()

	failImgProc := &failImageProcessor{failStep: "ycbcr"}

	est := estimator.NewHistogramEstimator(
		&successMockJPEGCodec{},
		failImgProc,
		&successMockCoefficientExtractor{},
	)

	_, _, _, _, _, err := est.EstimateCoverHistogram([]byte("stego"))
	if err == nil {
		t.Fatal("expected error")
	}
	var pe *estimator.PipelineError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PipelineError, got %T", err)
	}
	if pe.Step != "convert_to_ycbcr" {
		t.Errorf("expected step 'convert_to_ycbcr', got %q", pe.Step)
	}
}

func TestEstimateCoverHistogram_CropError(t *testing.T) {
	t.Parallel()

	failImgProc := &failImageProcessor{failStep: "crop"}

	est := estimator.NewHistogramEstimator(
		&successMockJPEGCodec{},
		failImgProc,
		&successMockCoefficientExtractor{},
	)

	_, _, _, _, _, err := est.EstimateCoverHistogram([]byte("stego"))
	if err == nil {
		t.Fatal("expected error")
	}
	var pe *estimator.PipelineError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PipelineError, got %T", err)
	}
	if pe.Step != "crop_image" {
		t.Errorf("expected step 'crop_image', got %q", pe.Step)
	}
}

func TestEstimateCoverHistogram_BlurError(t *testing.T) {
	t.Parallel()

	failImgProc := &failImageProcessor{failStep: "blur"}

	est := estimator.NewHistogramEstimator(
		&successMockJPEGCodec{},
		failImgProc,
		&successMockCoefficientExtractor{},
	)

	_, _, _, _, _, err := est.EstimateCoverHistogram([]byte("stego"))
	if err == nil {
		t.Fatal("expected error")
	}
	var pe *estimator.PipelineError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PipelineError, got %T", err)
	}
	if pe.Step != "apply_blur" {
		t.Errorf("expected step 'apply_blur', got %q", pe.Step)
	}
}

func TestEstimateCoverHistogram_ConvertToRGBError(t *testing.T) {
	t.Parallel()

	failImgProc := &failImageProcessor{failStep: "rgb"}

	est := estimator.NewHistogramEstimator(
		&successMockJPEGCodec{},
		failImgProc,
		&successMockCoefficientExtractor{},
	)

	_, _, _, _, _, err := est.EstimateCoverHistogram([]byte("stego"))
	if err == nil {
		t.Fatal("expected error")
	}
	var pe *estimator.PipelineError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PipelineError, got %T", err)
	}
	if pe.Step != "convert_to_rgb" {
		t.Errorf("expected step 'convert_to_rgb', got %q", pe.Step)
	}
}

func TestEstimateCoverHistogram_RecompressError(t *testing.T) {
	t.Parallel()

	failCodec := &failOnEncodeJPEGCodec{}

	est := estimator.NewHistogramEstimator(
		failCodec,
		&successMockImageProcessor{},
		&successMockCoefficientExtractor{},
	)

	_, _, _, _, _, err := est.EstimateCoverHistogram([]byte("stego"))
	if err == nil {
		t.Fatal("expected error")
	}
	var pe *estimator.PipelineError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PipelineError, got %T", err)
	}
	if pe.Step != "recompress" {
		t.Errorf("expected step 'recompress', got %q", pe.Step)
	}
}

func TestEstimateCoverHistogram_ExtractCoverCoeffError(t *testing.T) {
	t.Parallel()

	// First Extract (stego) succeeds, second Extract (cover) fails
	seqExtractor := &sequentialCoefficientExtractor{failOnCall: 2}

	est := estimator.NewHistogramEstimator(
		&successMockJPEGCodec{},
		&successMockImageProcessor{},
		seqExtractor,
	)

	_, _, _, _, _, err := est.EstimateCoverHistogram([]byte("stego"))
	if err == nil {
		t.Fatal("expected error")
	}
	var pe *estimator.PipelineError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PipelineError, got %T", err)
	}
	if pe.Step != "extract_cover_coefficients" {
		t.Errorf("expected step 'extract_cover_coefficients', got %q", pe.Step)
	}
}

// =============================================================================
// Additional test mocks
// =============================================================================

// failImageProcessor fails at a specific pipeline step.
type failImageProcessor struct {
	failStep string
}

func (m *failImageProcessor) ConvertToYCbCr(pixels []byte, _, _ int) ([]byte, error) {
	if m.failStep == "ycbcr" {
		return nil, errors.New("ycbcr conversion failed")
	}
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

func (m *failImageProcessor) ConvertToRGB(pixels []byte, _, _ int) ([]byte, error) {
	if m.failStep == "rgb" {
		return nil, errors.New("rgb conversion failed")
	}
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

func (m *failImageProcessor) CropImage(pixels []byte, w, h, ch, crop int) (cropped []byte, newWidth, newHeight int, err error) {
	if m.failStep == "crop" {
		return nil, 0, 0, errors.New("crop failed")
	}
	// Mirror the production CropImage semantics (Fridrich §3.2 top-left-only).
	newW := w - crop
	newH := h - crop
	if newW <= 0 || newH <= 0 {
		return nil, 0, 0, errors.New("crop too large")
	}
	return make([]byte, newW*newH*ch), newW, newH, nil
}

func (m *failImageProcessor) ApplyBlur(pixels []byte, _, _, _ int, _ float64) ([]byte, error) {
	if m.failStep == "blur" {
		return nil, errors.New("blur failed")
	}
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

// failOnEncodeJPEGCodec decodes successfully but fails on Encode.
type failOnEncodeJPEGCodec struct{}

func (m *failOnEncodeJPEGCodec) Decode(_ []byte) (pixels []byte, width, height int, err error) {
	return make([]byte, 16*16*3), 16, 16, nil
}

func (m *failOnEncodeJPEGCodec) Encode(_ []byte, _, _, _ int) ([]byte, error) {
	return nil, errors.New("encode failed")
}

func (m *failOnEncodeJPEGCodec) QualityFactor() int { return 75 }
func (m *failOnEncodeJPEGCodec) IsBaseline() bool   { return true }

// sequentialCoefficientExtractor fails on a specific call number.
type sequentialCoefficientExtractor struct {
	callCount  int
	failOnCall int
}

func (m *sequentialCoefficientExtractor) Extract(_ []byte) ([]estimator.DCTCoefficient, error) {
	m.callCount++
	if m.callCount == m.failOnCall {
		return nil, errors.New("extract failed")
	}
	return []estimator.DCTCoefficient{
		{Row: 1, Col: 2, Component: 0, Value: 1},
		{Row: 2, Col: 1, Component: 0, Value: 2},
		{Row: 2, Col: 2, Component: 0, Value: 3},
		{Row: 3, Col: 3, Component: 0, Value: 1},
	}, nil
}

// fuzzMockJPEGCodec is a test double that always returns an error for Decode.
type fuzzMockJPEGCodec struct{}

func (m *fuzzMockJPEGCodec) Decode(_ []byte) (pixels []byte, width, height int, err error) {
	return nil, 0, 0, errors.New("fuzz mock: decode not supported")
}

func (m *fuzzMockJPEGCodec) Encode(_ []byte, _, _, _ int) ([]byte, error) {
	return nil, errors.New("fuzz mock: encode not supported")
}

func (m *fuzzMockJPEGCodec) QualityFactor() int { return 75 }
func (m *fuzzMockJPEGCodec) IsBaseline() bool   { return true }

// fuzzMockImageProcessor is a test double for the ImageProcessor interface.
type fuzzMockImageProcessor struct{}

func (m *fuzzMockImageProcessor) ConvertToYCbCr(rgbPixels []byte, _, _ int) ([]byte, error) {
	return rgbPixels, nil
}

func (m *fuzzMockImageProcessor) ConvertToRGB(ycbcrPixels []byte, _, _ int) ([]byte, error) {
	return ycbcrPixels, nil
}

func (m *fuzzMockImageProcessor) CropImage(_ []byte, _, _, _, _ int) (cropped []byte, newWidth, newHeight int, err error) {
	return nil, 0, 0, errors.New("fuzz mock: crop not supported")
}

func (m *fuzzMockImageProcessor) ApplyBlur(pixels []byte, _, _, _ int, _ float64) ([]byte, error) {
	return pixels, nil
}

// fuzzMockCoefficientExtractor is a test double that returns an error for Extract.
type fuzzMockCoefficientExtractor struct{}

func (m *fuzzMockCoefficientExtractor) Extract(_ []byte) ([]estimator.DCTCoefficient, error) {
	return nil, errors.New("fuzz mock: extract not supported")
}

// =============================================================================
// Fuzz Tests for Histogram Estimator
// =============================================================================

// FuzzEstimateCoverHistogram tests EstimateCoverHistogram with arbitrary byte slices.
func FuzzEstimateCoverHistogram(f *testing.F) {
	allFF := make([]byte, 100)
	for i := range allFF {
		allFF[i] = 0xFF
	}

	seeds := make([][]byte, 0, 12)
	seeds = append(seeds,
		[]byte{},
		[]byte{0x00},
		[]byte{0xFF},
		[]byte{0xFF, 0xD8},
		[]byte{0xFF, 0xD8, 0xFF, 0xD9},
		[]byte{0xFF, 0xD8, 0xFF},
		[]byte{
			0xFF, 0xD8,
			0xFF, 0xE0,
			0x00, 0x10,
			0x4A, 0x46, 0x49, 0x46, 0x00,
			0x01, 0x01,
			0x00,
			0x00, 0x01,
			0x00, 0x01,
			0x00, 0x00,
			0xFF, 0xD9,
		},
		[]byte{0x89, 0x50, 0x4E, 0x47},
		[]byte("Not a JPEG image at all"),
		[]byte{0xFF, 0xD8, 0xFF, 0xE0, 0xFF, 0xFF},
		make([]byte, 100),
		allFF,
	)

	for _, seed := range seeds {
		f.Add(seed)
	}

	est := estimator.NewHistogramEstimator(
		&fuzzMockJPEGCodec{},
		&fuzzMockImageProcessor{},
		&fuzzMockCoefficientExtractor{},
	)

	f.Fuzz(func(t *testing.T, data []byte) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("EstimateCoverHistogram panicked with input length %d: %v",
					len(data), r)
			}
		}()

		stegoHists, coverHists, quality, coverTotalP, coverTotalAbsH1, err := est.EstimateCoverHistogram(data)

		if err != nil {
			return
		}

		if len(stegoHists) == 0 {
			t.Error("stegoHistograms is empty on success")
		}
		if len(coverHists) == 0 {
			t.Error("coverHistograms is empty on success")
		}
		if quality < 0 || quality > 100 {
			t.Errorf("quality out of range [0,100]: %d", quality)
		}
		if coverTotalP < 0 {
			t.Errorf("coverTotalP is negative: %d", coverTotalP)
		}
		if coverTotalAbsH1 < 0 {
			t.Errorf("coverTotalAbsH1 is negative: %d", coverTotalAbsH1)
		}
	})
}

// =============================================================================
// Benchmarks
// =============================================================================

func BenchmarkBuildHistograms(b *testing.B) {
	coeffs := createBenchmarkCoefficients(10000)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_ = estimator.BuildHistograms(coeffs, 640, 480)
	}
}

func createBenchmarkCoefficients(count int) []estimator.DCTCoefficient {
	coeffs := make([]estimator.DCTCoefficient, count)

	for i := 0; i < count; i++ {
		row := i % 8
		col := (i / 8) % 8
		value := int16((i % 11) - 5)

		coeffs[i] = estimator.DCTCoefficient{
			Value:     value,
			Row:       row,
			Col:       col,
			Component: 0,
		}
	}

	return coeffs
}
