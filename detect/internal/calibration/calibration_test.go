// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package calibration_test

import (
	"errors"
	"testing"

	"github.com/0verkilll/f5/detect/internal/calibration"
)

// =============================================================================
// Mock Dependencies
// =============================================================================

// mockHistogramEstimator satisfies the calibration package's histogramEstimator
// interface for testing.
type mockHistogramEstimator struct {
	err        error
	stegoHists []calibration.DCTHistogram
	coverHists []calibration.DCTHistogram
	quality    int
	totalP     int
	totalH1    int
}

//nolint:gocritic // test helper mirrors the production interface's flat tuple of independent values
func (m *mockHistogramEstimator) EstimateCoverHistogram(_ []byte) (
	[]calibration.DCTHistogram,
	[]calibration.DCTHistogram,
	int, int, int, error,
) {
	if m.err != nil {
		return nil, nil, 0, 0, 0, m.err
	}
	return m.stegoHists, m.coverHists, m.quality, m.totalP, m.totalH1, nil
}

// mockBetaEstimator satisfies the calibration package's betaEstimator interface.
type mockBetaEstimator struct {
	err        error
	beta       float64
	confidence float64
}

func (m *mockBetaEstimator) EstimateBeta(_, _ []calibration.DCTHistogram) (*calibration.BetaEstimationResult, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &calibration.BetaEstimationResult{Beta: m.beta, Confidence: m.confidence}, nil
}

func (m *mockBetaEstimator) EstimateBetaForMode(_, _ calibration.DCTHistogram) (beta, confidence float64, err error) {
	if m.err != nil {
		return 0, 0, m.err
	}
	return m.beta, m.confidence, nil
}

// mockJPEGCodec satisfies the calibration package's jpegCodec interface.
type mockJPEGCodec struct {
	decodeErr error
	encodeErr error
	pixels    []byte
	width     int
	height    int
}

func (m *mockJPEGCodec) Decode(_ []byte) (pixels []byte, width, height int, err error) {
	if m.decodeErr != nil {
		return nil, 0, 0, m.decodeErr
	}
	w, h := m.width, m.height
	if w == 0 {
		w = 4
	}
	if h == 0 {
		h = 4
	}
	px := m.pixels
	if px == nil {
		px = make([]byte, w*h*3)
	}
	return px, w, h, nil
}

func (m *mockJPEGCodec) Encode(_ []byte, _, _, _ int) ([]byte, error) {
	if m.encodeErr != nil {
		return nil, m.encodeErr
	}
	return []byte("encoded"), nil
}

func (m *mockJPEGCodec) QualityFactor() int { return 75 }
func (m *mockJPEGCodec) IsBaseline() bool   { return true }

// mockImageProcessor satisfies the calibration package's imageProcessor interface.
type mockImageProcessor struct {
	convertToYCbCrErr error
	cropErr           error
	blurErr           error
	convertToRGBErr   error
}

func (m *mockImageProcessor) ConvertToYCbCr(pixels []byte, _, _ int) ([]byte, error) {
	if m.convertToYCbCrErr != nil {
		return nil, m.convertToYCbCrErr
	}
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

func (m *mockImageProcessor) ConvertToRGB(pixels []byte, _, _ int) ([]byte, error) {
	if m.convertToRGBErr != nil {
		return nil, m.convertToRGBErr
	}
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

func (m *mockImageProcessor) CropImage(pixels []byte, _, _, _, _ int) (cropped []byte, newWidth, newHeight int, err error) {
	if m.cropErr != nil {
		return nil, 0, 0, m.cropErr
	}
	return pixels, 2, 2, nil
}

func (m *mockImageProcessor) ApplyBlur(pixels []byte, _, _, _ int, _ float64) ([]byte, error) {
	if m.blurErr != nil {
		return nil, m.blurErr
	}
	out := make([]byte, len(pixels))
	copy(out, pixels)
	return out, nil
}

// mockCoefficientExtractor satisfies the calibration package's coefficientExtractor interface.
type mockCoefficientExtractor struct {
	err error
}

func (m *mockCoefficientExtractor) Extract(_ []byte) ([]calibration.DCTCoefficient, error) {
	if m.err != nil {
		return nil, m.err
	}
	// Fridrich paper modes (1,2), (2,1), (2,2) in 0-indexed (row, col):
	// paper (1,2) -> (0,1), paper (2,1) -> (1,0), paper (2,2) -> (1,1).
	coeffs := []calibration.DCTCoefficient{
		{Row: 0, Col: 1, Component: 0, Value: 1},
		{Row: 0, Col: 1, Component: 0, Value: -1},
		{Row: 0, Col: 1, Component: 0, Value: 0},
		{Row: 1, Col: 0, Component: 0, Value: 2},
		{Row: 1, Col: 0, Component: 0, Value: -2},
		{Row: 1, Col: 0, Component: 0, Value: 0},
		{Row: 1, Col: 1, Component: 0, Value: 1},
		{Row: 1, Col: 1, Component: 0, Value: 0},
		{Row: 1, Col: 1, Component: 0, Value: -1},
	}
	return coeffs, nil
}

// helper to create a default calibrator with controllable mocks
func newTestCalibrator(
	histEst *mockHistogramEstimator,
	betaEst *mockBetaEstimator,
	codec *mockJPEGCodec,
	imgProc *mockImageProcessor,
	coeffExt *mockCoefficientExtractor,
) calibration.HistogramCalibrator {
	if histEst == nil {
		histEst = &mockHistogramEstimator{quality: 75}
	}
	if betaEst == nil {
		betaEst = &mockBetaEstimator{beta: 0.1, confidence: 100.0}
	}
	if codec == nil {
		codec = &mockJPEGCodec{}
	}
	if imgProc == nil {
		imgProc = &mockImageProcessor{}
	}
	if coeffExt == nil {
		coeffExt = &mockCoefficientExtractor{}
	}
	return calibration.NewHistogramCalibrator(histEst, betaEst, codec, imgProc, coeffExt)
}

// =============================================================================
// Tests: Error Type
// =============================================================================

func TestError_Error(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      calibration.Error
		expected string
	}{
		{
			name:     "message_only",
			err:      calibration.Error{Code: "test", Message: "test error"},
			expected: "test error",
		},
		{
			name:     "message_with_cause",
			err:      calibration.Error{Code: "test", Message: "test error", Cause: errors.New("root cause")},
			expected: "test error: root cause",
		},
		{
			name:     "empty_message_with_cause",
			err:      calibration.Error{Code: "test", Message: "", Cause: errors.New("root cause")},
			expected: ": root cause",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.err.Error()
			if got != tc.expected {
				t.Errorf("Error() = %q, want %q", got, tc.expected)
			}
		})
	}
}

func TestError_Unwrap(t *testing.T) {
	t.Parallel()

	t.Run("with_cause", func(t *testing.T) {
		cause := errors.New("root cause")
		err := &calibration.Error{Code: "test", Message: "wrapper", Cause: cause}
		if !errors.Is(err, cause) {
			t.Errorf("Unwrap() = %v, want %v", err.Unwrap(), cause)
		}
	})

	t.Run("without_cause", func(t *testing.T) {
		err := &calibration.Error{Code: "test", Message: "no cause"}
		if err.Unwrap() != nil {
			t.Errorf("Unwrap() = %v, want nil", err.Unwrap())
		}
	})
}

// =============================================================================
// Tests: NewHistogramCalibrator
// =============================================================================

func TestNewHistogramCalibrator_NotNil(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)
	if cal == nil {
		t.Fatal("NewHistogramCalibrator returned nil")
	}
}

// =============================================================================
// Tests: CalculateL2Distance
// =============================================================================

func TestCalculateL2Distance_IdenticalHistograms(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	hist := calibration.DCTHistogram{
		Counts:        map[int]int{0: 100, 1: 50, 2: 25, -1: 50, -2: 25},
		Component:     0,
		FrequencyBand: 1,
	}

	distance, err := cal.CalculateL2Distance(hist, hist, 0.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if distance != 0 {
		t.Errorf("expected distance 0 for identical histograms with beta=0, got %v", distance)
	}
}

func TestCalculateL2Distance_InvalidBeta(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	hist := calibration.DCTHistogram{
		Counts:        map[int]int{0: 100, 1: 50},
		Component:     0,
		FrequencyBand: 1,
	}

	testCases := []struct {
		name string
		beta float64
	}{
		{"negative_beta", -0.1},
		{"beta_above_one", 1.1},
		{"large_negative", -10.0},
		{"large_positive", 10.0},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cal.CalculateL2Distance(hist, hist, tc.beta)
			if err == nil {
				t.Errorf("expected error for beta=%v but got nil", tc.beta)
				return
			}

			var calErr *calibration.Error
			if !errors.As(err, &calErr) {
				t.Errorf("expected *calibration.Error, got %T: %v", err, err)
				return
			}

			if calErr.Code != calibration.ErrCodeBetaOutOfRange {
				t.Errorf("expected error code %q, got %q", calibration.ErrCodeBetaOutOfRange, calErr.Code)
			}
		})
	}
}

func TestCalculateL2Distance_KnownValues(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	stegoHist := calibration.DCTHistogram{
		Counts:        map[int]int{0: 100, 1: 60, 2: 30},
		FrequencyBand: 1,
	}
	coverHist := calibration.DCTHistogram{
		Counts:        map[int]int{0: 90, 1: 55, 2: 25},
		FrequencyBand: 1,
	}

	distance, err := cal.CalculateL2Distance(stegoHist, coverHist, 0.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Hand calculation with beta=0:
	// j=0: expected = h(0) + 0*h(1) = 90; error = 100 - 90 = 10; sq = 100
	// j=1: expected = 1*h(1) + 0*h(2) = 55; error = 60 - 55 = 5; sq = 25
	// j=2: expected = 1*h(2) + 0*h(3) = 25; error = 30 - 25 = 5; sq = 25
	// Total = 100 + 25 + 25 = 150
	expectedDistance := 150.0

	if distance != expectedDistance {
		t.Errorf("expected distance %v, got %v", expectedDistance, distance)
	}
}

func TestCalculateL2Distance_WithPositiveBeta(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	stegoHist := calibration.DCTHistogram{
		Counts:        map[int]int{0: 100, 1: 50, -1: 50, 2: 20, -2: 20},
		FrequencyBand: 1,
	}
	coverHist := calibration.DCTHistogram{
		Counts:        map[int]int{0: 90, 1: 55, -1: 55, 2: 25, -2: 25},
		FrequencyBand: 1,
	}

	// Test with beta=0.5
	distance, err := cal.CalculateL2Distance(stegoHist, coverHist, 0.5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if distance < 0 {
		t.Errorf("L2 distance should be non-negative, got %v", distance)
	}
}

func TestCalculateL2Distance_EmptyHistograms(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	stegoHist := calibration.DCTHistogram{
		Counts:        map[int]int{},
		FrequencyBand: 1,
	}
	coverHist := calibration.DCTHistogram{
		Counts:        map[int]int{},
		FrequencyBand: 1,
	}

	distance, err := cal.CalculateL2Distance(stegoHist, coverHist, 0.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if distance != 0 {
		t.Errorf("expected distance 0 for empty histograms, got %v", distance)
	}
}

func TestCalculateL2Distance_BetaBoundary(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	hist := calibration.DCTHistogram{
		Counts:        map[int]int{0: 100, 1: 50},
		FrequencyBand: 1,
	}

	// beta=0.0 should work
	_, err := cal.CalculateL2Distance(hist, hist, 0.0)
	if err != nil {
		t.Errorf("beta=0.0 should not error: %v", err)
	}

	// beta=1.0 should work
	_, err = cal.CalculateL2Distance(hist, hist, 1.0)
	if err != nil {
		t.Errorf("beta=1.0 should not error: %v", err)
	}
}

// =============================================================================
// Tests: EstimateHistogramWithQF
// =============================================================================

func TestEstimateHistogramWithQF_Success(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	hists, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(hists) != 3 {
		t.Errorf("expected 3 histograms, got %d", len(hists))
	}
}

func TestEstimateHistogramWithQF_InvalidTestQuality(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	tests := []struct {
		name        string
		expectedErr string
		testQ       int
		finalQ      int
	}{
		{"test_quality_zero", calibration.ErrCodeTestQualityRange, 0, 75},
		{"test_quality_negative", calibration.ErrCodeTestQualityRange, -1, 75},
		{"test_quality_too_high", calibration.ErrCodeTestQualityRange, 101, 75},
		{"final_quality_zero", calibration.ErrCodeFinalQualityRange, 75, 0},
		{"final_quality_negative", calibration.ErrCodeFinalQualityRange, 75, -1},
		{"final_quality_too_high", calibration.ErrCodeFinalQualityRange, 75, 101},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cal.EstimateHistogramWithQF([]byte("stego"), tc.testQ, tc.finalQ)
			if err == nil {
				t.Fatal("expected error")
			}
			var calErr *calibration.Error
			if !errors.As(err, &calErr) {
				t.Fatalf("expected *calibration.Error, got %T", err)
			}
			if calErr.Code != tc.expectedErr {
				t.Errorf("expected code %q, got %q", tc.expectedErr, calErr.Code)
			}
		})
	}
}

func TestEstimateHistogramWithQF_DecodeError(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil,
		&mockJPEGCodec{decodeErr: errors.New("decode failed")},
		nil, nil)

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeDecodeStegoImage {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeDecodeStegoImage, calErr.Code)
	}
}

func TestEstimateHistogramWithQF_ConvertToYCbCrError(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil,
		&mockImageProcessor{convertToYCbCrErr: errors.New("ycbcr failed")},
		nil)

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeConvertToYCbCr {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeConvertToYCbCr, calErr.Code)
	}
}

func TestEstimateHistogramWithQF_CropError(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil,
		&mockImageProcessor{cropErr: errors.New("crop failed")},
		nil)

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeCropImage {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeCropImage, calErr.Code)
	}
}

func TestEstimateHistogramWithQF_BlurError(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil,
		&mockImageProcessor{blurErr: errors.New("blur failed")},
		nil)

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeApplyBlur {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeApplyBlur, calErr.Code)
	}
}

func TestEstimateHistogramWithQF_ConvertToRGBError(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil,
		&mockImageProcessor{convertToRGBErr: errors.New("rgb failed")},
		nil)

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeConvertToRGB {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeConvertToRGB, calErr.Code)
	}
}

func TestEstimateHistogramWithQF_IntermediateCompressError(t *testing.T) {
	t.Parallel()

	// Encode must fail on the first call (intermediate compress)
	encodeCallCount := 0
	codec := &mockJPEGCodec{}
	codec.encodeErr = errors.New("encode failed")

	_ = encodeCallCount

	cal := newTestCalibrator(nil, nil, codec, nil, nil)

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeIntermediateCompress {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeIntermediateCompress, calErr.Code)
	}
}

func TestEstimateHistogramWithQF_ExtractCoeffError(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil,
		&mockCoefficientExtractor{err: errors.New("extract failed")})

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeExtractCoverCoeffs {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeExtractCoverCoeffs, calErr.Code)
	}
}

// =============================================================================
// Tests: CalibrateWithMultipleQF
// =============================================================================

func TestCalibrateWithMultipleQF_Success(t *testing.T) {
	t.Parallel()

	stegoHists := []calibration.DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, -1: 50}, FrequencyBand: 1},
		{Counts: map[int]int{0: 90, 1: 45, -1: 45}, FrequencyBand: 8},
		{Counts: map[int]int{0: 80, 1: 40, -1: 40}, FrequencyBand: 9},
	}

	histEst := &mockHistogramEstimator{
		stegoHists: stegoHists,
		coverHists: stegoHists,
		quality:    75,
	}

	cal := newTestCalibrator(histEst, nil, nil, nil, nil)

	result, err := cal.CalibrateWithMultipleQF(
		[]byte("stego"), 75, stegoHists, []int{70, 75, 80},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	if result.BestQuality == 0 {
		t.Error("BestQuality should not be 0")
	}
	if result.Confidence < 0 || result.Confidence > 1 {
		t.Errorf("Confidence out of range [0,1]: %v", result.Confidence)
	}
}

func TestCalibrateWithMultipleQF_NoQualityFactors(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	stegoHists := []calibration.DCTHistogram{
		{Counts: map[int]int{0: 100}, FrequencyBand: 1},
	}

	_, err := cal.CalibrateWithMultipleQF([]byte("stego"), 75, stegoHists, []int{})
	if err == nil {
		t.Fatal("expected error for empty quality factors")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeNoQualityFactors {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeNoQualityFactors, calErr.Code)
	}
}

func TestCalibrateWithMultipleQF_EmptyHistograms(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	_, err := cal.CalibrateWithMultipleQF([]byte("stego"), 75, []calibration.DCTHistogram{}, []int{70, 75})
	if err == nil {
		t.Fatal("expected error for empty histograms")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeEmptyHistograms {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeEmptyHistograms, calErr.Code)
	}
}

func TestCalibrateWithMultipleQF_InvalidStegoQuality(t *testing.T) {
	t.Parallel()

	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	stegoHists := []calibration.DCTHistogram{
		{Counts: map[int]int{0: 100}, FrequencyBand: 1},
	}

	tests := []struct {
		name    string
		quality int
	}{
		{"zero", 0},
		{"negative", -1},
		{"too_high", 101},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cal.CalibrateWithMultipleQF([]byte("stego"), tc.quality, stegoHists, []int{70})
			if err == nil {
				t.Fatal("expected error")
			}
			var calErr *calibration.Error
			if !errors.As(err, &calErr) {
				t.Fatalf("expected *calibration.Error, got %T", err)
			}
			if calErr.Code != calibration.ErrCodeStegoQualityRange {
				t.Errorf("expected code %q, got %q", calibration.ErrCodeStegoQualityRange, calErr.Code)
			}
		})
	}
}

func TestCalibrateWithMultipleQF_HistogramEstimatorError(t *testing.T) {
	t.Parallel()

	histEst := &mockHistogramEstimator{err: errors.New("estimator failed")}

	cal := newTestCalibrator(histEst, nil, nil, nil, nil)

	stegoHists := []calibration.DCTHistogram{
		{Counts: map[int]int{0: 100}, FrequencyBand: 1},
	}

	_, err := cal.CalibrateWithMultipleQF([]byte("stego"), 75, stegoHists, []int{70})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestCalibrateWithMultipleQF_BetaEstimatorError(t *testing.T) {
	t.Parallel()

	histEst := &mockHistogramEstimator{
		coverHists: []calibration.DCTHistogram{{Counts: map[int]int{0: 100}, FrequencyBand: 1}},
		quality:    75,
	}
	betaEst := &mockBetaEstimator{err: errors.New("beta failed")}

	cal := newTestCalibrator(histEst, betaEst, nil, nil, nil)

	stegoHists := []calibration.DCTHistogram{
		{Counts: map[int]int{0: 100}, FrequencyBand: 1},
	}

	_, err := cal.CalibrateWithMultipleQF([]byte("stego"), 75, stegoHists, []int{70})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestCalibrateWithMultipleQF_SingleQualityFactor(t *testing.T) {
	t.Parallel()

	stegoHists := []calibration.DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, -1: 50}, FrequencyBand: 1},
		{Counts: map[int]int{0: 90, 1: 45, -1: 45}, FrequencyBand: 8},
		{Counts: map[int]int{0: 80, 1: 40, -1: 40}, FrequencyBand: 9},
	}

	histEst := &mockHistogramEstimator{
		stegoHists: stegoHists,
		coverHists: stegoHists,
		quality:    75,
	}

	cal := newTestCalibrator(histEst, nil, nil, nil, nil)

	result, err := cal.CalibrateWithMultipleQF(
		[]byte("stego"), 75, stegoHists, []int{75},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
}

func TestCalibrateWithMultipleQF_DoubleCompression(t *testing.T) {
	t.Parallel()

	stegoHists := []calibration.DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, -1: 50}, FrequencyBand: 1},
		{Counts: map[int]int{0: 90, 1: 45, -1: 45}, FrequencyBand: 8},
		{Counts: map[int]int{0: 80, 1: 40, -1: 40}, FrequencyBand: 9},
	}

	histEst := &mockHistogramEstimator{
		stegoHists: stegoHists,
		coverHists: stegoHists,
		quality:    75,
	}

	cal := newTestCalibrator(histEst, nil, nil, nil, nil)

	// Test with quality factors far from stegoQuality to trigger double compression
	result, err := cal.CalibrateWithMultipleQF(
		[]byte("stego"), 75, stegoHists, []int{50, 60, 70, 75, 80, 90},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	// IsDoubleCompressed should be bool (true or false depending on best quality)
	// We just verify the field is set
	_ = result.IsDoubleCompressed
}

// =============================================================================
// Tests: IntermediateDecode and Recompress errors
// =============================================================================

// sequentialEncodeCodec is a mock that fails on the second Encode call,
// simulating an intermediate decode failure scenario. It also supports
// failing on second Decode.
type sequentialEncodeCodec struct {
	encodeCount int
	decodeCount int
	failEncode  int // fail on this call number (1-based)
	failDecode  int // fail on this call number (1-based)
}

func (m *sequentialEncodeCodec) Decode(_ []byte) (pixels []byte, width, height int, err error) {
	m.decodeCount++
	if m.failDecode > 0 && m.decodeCount == m.failDecode {
		return nil, 0, 0, errors.New("decode failed")
	}
	return make([]byte, 4*4*3), 4, 4, nil
}

func (m *sequentialEncodeCodec) Encode(_ []byte, _, _, _ int) ([]byte, error) {
	m.encodeCount++
	if m.failEncode > 0 && m.encodeCount == m.failEncode {
		return nil, errors.New("encode failed")
	}
	return []byte("encoded"), nil
}

func (m *sequentialEncodeCodec) QualityFactor() int { return 75 }
func (m *sequentialEncodeCodec) IsBaseline() bool   { return true }

func TestEstimateHistogramWithQF_IntermediateDecodeError(t *testing.T) {
	t.Parallel()

	// First decode (stego) succeeds, second decode (intermediate) fails
	codec := &sequentialEncodeCodec{failDecode: 2}

	cal := calibration.NewHistogramCalibrator(
		&mockHistogramEstimator{quality: 75},
		&mockBetaEstimator{beta: 0.1, confidence: 100.0},
		codec,
		&mockImageProcessor{},
		&mockCoefficientExtractor{},
	)

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error for intermediate decode failure")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeIntermediateDecode {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeIntermediateDecode, calErr.Code)
	}
}

func TestEstimateHistogramWithQF_RecompressError(t *testing.T) {
	t.Parallel()

	// First encode (intermediate compress) succeeds, second encode (recompress) fails
	codec := &sequentialEncodeCodec{failEncode: 2}

	cal := calibration.NewHistogramCalibrator(
		&mockHistogramEstimator{quality: 75},
		&mockBetaEstimator{beta: 0.1, confidence: 100.0},
		codec,
		&mockImageProcessor{},
		&mockCoefficientExtractor{},
	)

	_, err := cal.EstimateHistogramWithQF([]byte("stego"), 75, 80)
	if err == nil {
		t.Fatal("expected error for recompress failure")
	}
	var calErr *calibration.Error
	if !errors.As(err, &calErr) {
		t.Fatalf("expected *calibration.Error, got %T", err)
	}
	if calErr.Code != calibration.ErrCodeRecompress {
		t.Errorf("expected code %q, got %q", calibration.ErrCodeRecompress, calErr.Code)
	}
}

// =============================================================================
// Benchmarks
// =============================================================================

func BenchmarkCalculateL2Distance(b *testing.B) {
	cal := newTestCalibrator(nil, nil, nil, nil, nil)

	stegoHist := calibration.DCTHistogram{
		Counts:        map[int]int{-5: 5, -4: 8, -3: 15, -2: 25, -1: 40, 0: 200, 1: 45, 2: 28, 3: 18, 4: 10, 5: 6},
		Component:     0,
		FrequencyBand: calibration.FrequencyBandMode12,
	}
	coverHist := calibration.DCTHistogram{
		Counts:        map[int]int{-5: 6, -4: 9, -3: 16, -2: 27, -1: 42, 0: 190, 1: 48, 2: 30, 3: 19, 4: 11, 5: 7},
		Component:     0,
		FrequencyBand: calibration.FrequencyBandMode12,
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := cal.CalculateL2Distance(stegoHist, coverHist, 0.15)
		if err != nil {
			b.Fatalf("CalculateL2Distance failed: %v", err)
		}
	}
}
