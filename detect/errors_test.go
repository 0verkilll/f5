// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"errors"
	"math"
	"testing"
)

// TestErrorCreationAndErrorMethod tests Error creation and Error() method.
func TestErrorCreationAndErrorMethod(t *testing.T) {
	tests := []struct {
		name         string
		message      string
		expectedMsg  string
		code         ErrorCode
		expectedCode ErrorCode
	}{
		{
			name:         "empty histogram error",
			code:         ErrEmptyHistogram,
			message:      "histogram contains no data",
			expectedMsg:  "histogram contains no data",
			expectedCode: ErrEmptyHistogram,
		},
		{
			name:         "invalid quality error",
			code:         ErrInvalidQuality,
			message:      "quality factor 150 is out of valid range [1, 100]",
			expectedMsg:  "quality factor 150 is out of valid range [1, 100]",
			expectedCode: ErrInvalidQuality,
		},
		{
			name:         "invalid beta error",
			code:         ErrInvalidBeta,
			message:      "beta -0.5 is out of valid range [0, 1]",
			expectedMsg:  "beta -0.5 is out of valid range [0, 1]",
			expectedCode: ErrInvalidBeta,
		},
		{
			name:         "calibration failed error",
			code:         ErrCalibrationFailed,
			message:      "multi-QF calibration failed: no valid quality factors",
			expectedMsg:  "multi-QF calibration failed: no valid quality factors",
			expectedCode: ErrCalibrationFailed,
		},
		{
			name:         "extraction failed error",
			code:         ErrExtractionFailed,
			message:      "failed to extract DCT coefficients",
			expectedMsg:  "failed to extract DCT coefficients",
			expectedCode: ErrExtractionFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := NewError(tt.code, tt.message)

			if err.Code != tt.expectedCode {
				t.Errorf("expected code %v, got %v", tt.expectedCode, err.Code)
			}

			if err.Error() != tt.expectedMsg {
				t.Errorf("expected message %q, got %q", tt.expectedMsg, err.Error())
			}
		})
	}
}

// TestErrorWrapping tests error wrapping with Unwrap().
func TestErrorWrapping(t *testing.T) {
	rootCause := errors.New("underlying JPEG parse error")

	wrappedErr := WrapError(ErrExtractionFailed, "coefficient extraction failed", rootCause)

	if wrappedErr.Error() != "coefficient extraction failed" {
		t.Errorf("expected message %q, got %q", "coefficient extraction failed", wrappedErr.Error())
	}

	unwrapped := wrappedErr.Unwrap()
	if !errors.Is(unwrapped, rootCause) {
		t.Errorf("expected unwrapped error to be root cause, got %v", unwrapped)
	}

	if !errors.Is(wrappedErr, rootCause) {
		t.Error("errors.Is should find root cause in chain")
	}

	noWrapErr := NewError(ErrEmptyHistogram, "empty histogram")
	if noWrapErr.Unwrap() != nil {
		t.Error("Unwrap on error without cause should return nil")
	}

	level1 := WrapError(ErrCalibrationFailed, "calibration failed", rootCause)
	level2 := WrapError(ErrExtractionFailed, "extraction failed", level1)

	if !errors.Is(level2, rootCause) {
		t.Error("errors.Is should find root cause through multiple wrapping levels")
	}
}

// =============================================================================
// Tests: ErrorCode.String()
// =============================================================================

func TestErrorCode_String(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		expected string
		code     ErrorCode
	}{
		{"ErrEmptyHistogram", "ErrEmptyHistogram", ErrEmptyHistogram},
		{"ErrInvalidQuality", "ErrInvalidQuality", ErrInvalidQuality},
		{"ErrInvalidBeta", "ErrInvalidBeta", ErrInvalidBeta},
		{"ErrCalibrationFailed", "ErrCalibrationFailed", ErrCalibrationFailed},
		{"ErrExtractionFailed", "ErrExtractionFailed", ErrExtractionFailed},
		{"ErrValidationFailed", "ErrValidationFailed", ErrValidationFailed},
		{"ErrPanicRecovered", "ErrPanicRecovered", ErrPanicRecovered},
		{"ErrInvalidResult", "ErrInvalidResult", ErrInvalidResult},
		{"unknown", "ErrUnknown", ErrorCode(999)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.code.String()
			if got != tc.expected {
				t.Errorf("ErrorCode(%d).String() = %q, expected %q", tc.code, got, tc.expected)
			}
		})
	}
}

// =============================================================================
// Tests: codeToI18nKey
// =============================================================================

func TestCodeToI18nKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		expected string
		code     ErrorCode
	}{
		{"ErrEmptyHistogram", "error.empty_histogram", ErrEmptyHistogram},
		{"ErrInvalidQuality", "error.invalid_quality", ErrInvalidQuality},
		{"ErrInvalidBeta", "error.invalid_beta", ErrInvalidBeta},
		{"ErrCalibrationFailed", "error.calibration_failed", ErrCalibrationFailed},
		{"ErrExtractionFailed", "error.extraction_failed", ErrExtractionFailed},
		{"ErrValidationFailed", "error.validation_failed", ErrValidationFailed},
		{"ErrPanicRecovered", "error.panic_recovered", ErrPanicRecovered},
		{"ErrInvalidResult", "error.invalid_result", ErrInvalidResult},
		{"unknown", "error.unknown", ErrorCode(999)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := codeToI18nKey(tc.code)
			if got != tc.expected {
				t.Errorf("codeToI18nKey(%d) = %q, expected %q", tc.code, got, tc.expected)
			}
		})
	}
}

// =============================================================================
// Tests: Error.Error() with I18nKey
// =============================================================================

func TestError_Error_WithI18nKey(t *testing.T) {
	t.Parallel()

	// Without translator, should return message (i18n key lookup returns default)
	SetTranslator(nil)

	err := &Error{
		Code:    ErrEmptyHistogram,
		Message: "default message",
		I18nKey: "error.empty_histogram",
	}

	got := err.Error()
	if got != "default message" {
		t.Errorf("expected %q, got %q", "default message", got)
	}

	// Without i18n key, should return message directly
	err2 := &Error{
		Code:    ErrEmptyHistogram,
		Message: "direct message",
	}
	if err2.Error() != "direct message" {
		t.Errorf("expected %q, got %q", "direct message", err2.Error())
	}
}

// =============================================================================
// Tests: Convenience Error Constructors
// =============================================================================

func TestConvenienceErrorConstructors(t *testing.T) {
	t.Parallel()

	// Ensure no translator is set so we get default English messages
	SetTranslator(nil)

	cause := errors.New("test cause")

	tests := []struct {
		constructor  func() *Error
		name         string
		expectedCode ErrorCode
	}{
		{ErrNotBaselineJPEG, "ErrNotBaselineJPEG", ErrExtractionFailed},
		{ErrInvalidImageDimensions, "ErrInvalidImageDimensions", ErrExtractionFailed},
		{ErrNilPixelData, "ErrNilPixelData", ErrExtractionFailed},
		{ErrInvalidDimensionsOrChannels, "ErrInvalidDimensionsOrChannels", ErrExtractionFailed},
		{ErrQualityOutOfRange, "ErrQualityOutOfRange", ErrInvalidQuality},
		{ErrNilRGBPixels, "ErrNilRGBPixels", ErrExtractionFailed},
		{ErrNilYCbCrPixels, "ErrNilYCbCrPixels", ErrExtractionFailed},
		{ErrNegativeCropSize, "ErrNegativeCropSize", ErrExtractionFailed},
		{ErrMatrixKOutOfRange, "ErrMatrixKOutOfRange", ErrInvalidBeta},
		{ErrNoQualityFactors, "ErrNoQualityFactors", ErrCalibrationFailed},
		{ErrBetaOutOfRange, "ErrBetaOutOfRange", ErrInvalidBeta},
		{ErrEmptyHistograms, "ErrEmptyHistograms", ErrEmptyHistogram},
		{ErrTestQualityOutOfRange, "ErrTestQualityOutOfRange", ErrInvalidQuality},
		{ErrFinalQualityOutOfRange, "ErrFinalQualityOutOfRange", ErrInvalidQuality},
		{ErrStegoQualityOutOfRange, "ErrStegoQualityOutOfRange", ErrInvalidQuality},
		{ErrImageNil, "ErrImageNil", ErrExtractionFailed},
		{ErrImageEmpty, "ErrImageEmpty", ErrExtractionFailed},
		{ErrMissingSOI, "ErrMissingSOI", ErrExtractionFailed},
		{ErrNilEncoder, "ErrNilEncoder", ErrExtractionFailed},
		{ErrInvalidConfidence, "ErrInvalidConfidence", ErrInvalidResult},
		{ErrInvalidBetaValue, "ErrInvalidBetaValue", ErrInvalidResult},
		{ErrInvalidMessageLength, "ErrInvalidMessageLength", ErrInvalidResult},
		{ErrPanicInAnalyze, "ErrPanicInAnalyze", ErrPanicRecovered},
		{ErrPanicInDetectF5, "ErrPanicInDetectF5", ErrPanicRecovered},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.constructor()
			if err == nil {
				t.Fatal("constructor returned nil")
			}
			if err.Code != tc.expectedCode {
				t.Errorf("expected code %v, got %v", tc.expectedCode, err.Code)
			}
			if err.Error() == "" {
				t.Error("expected non-empty error message")
			}
			if err.I18nKey == "" {
				t.Error("expected non-empty I18nKey")
			}
		})
	}

	// Test constructors that take a cause
	wrapTests := []struct {
		constructor  func(error) *Error
		name         string
		expectedCode ErrorCode
	}{
		{ErrDecodeFailed, "ErrDecodeFailed", ErrExtractionFailed},
		{ErrEncoderQualityFailed, "ErrEncoderQualityFailed", ErrExtractionFailed},
		{ErrEncodingFailed, "ErrEncodingFailed", ErrExtractionFailed},
		{ErrExtractStegoCoefficients, "ErrExtractStegoCoefficients", ErrExtractionFailed},
		{ErrDecodeStegoImage, "ErrDecodeStegoImage", ErrExtractionFailed},
		{ErrConvertToYCbCr, "ErrConvertToYCbCr", ErrExtractionFailed},
		{ErrCropImage, "ErrCropImage", ErrExtractionFailed},
		{ErrApplyBlur, "ErrApplyBlur", ErrExtractionFailed},
		{ErrConvertToRGB, "ErrConvertToRGB", ErrExtractionFailed},
		{ErrRecompress, "ErrRecompress", ErrExtractionFailed},
		{ErrIntermediateCompress, "ErrIntermediateCompress", ErrExtractionFailed},
		{ErrIntermediateDecode, "ErrIntermediateDecode", ErrExtractionFailed},
		{ErrExtractCoverCoefficients, "ErrExtractCoverCoefficients", ErrExtractionFailed},
		{ErrEstimateCoverHistogram, "ErrEstimateCoverHistogram", ErrExtractionFailed},
		{ErrEstimateBeta, "ErrEstimateBeta", ErrInvalidBeta},
		{ErrCoeffExtraction, "ErrCoeffExtraction", ErrExtractionFailed},
	}

	for _, tc := range wrapTests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.constructor(cause)
			if err == nil {
				t.Fatal("constructor returned nil")
			}
			if err.Code != tc.expectedCode {
				t.Errorf("expected code %v, got %v", tc.expectedCode, err.Code)
			}
			if err.Error() == "" {
				t.Error("expected non-empty error message")
			}
			if !errors.Is(err, cause) {
				t.Error("expected cause to be preserved")
			}
		})
	}

	// Test constructors with arguments
	t.Run("ErrPixelLengthMismatch", func(t *testing.T) {
		err := ErrPixelLengthMismatch(100, 192, 8, 8)
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrExtractionFailed {
			t.Errorf("expected code %v, got %v", ErrExtractionFailed, err.Code)
		}
	})

	t.Run("ErrCropTooLarge", func(t *testing.T) {
		err := ErrCropTooLarge(8, 16, 16)
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrExtractionFailed {
			t.Errorf("expected code %v, got %v", ErrExtractionFailed, err.Code)
		}
	})

	t.Run("ErrImageTooLarge", func(t *testing.T) {
		err := ErrImageTooLarge(200*1024*1024, MaxImageSize)
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrExtractionFailed {
			t.Errorf("expected code %v, got %v", ErrExtractionFailed, err.Code)
		}
	})

	t.Run("ErrImageTooSmall", func(t *testing.T) {
		err := ErrImageTooSmall(5, MinImageSize)
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrValidationFailed {
			t.Errorf("expected code %v, got %v", ErrValidationFailed, err.Code)
		}
	})

	t.Run("ErrMissingEOI", func(t *testing.T) {
		err := ErrMissingEOI()
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrValidationFailed {
			t.Errorf("expected code %v, got %v", ErrValidationFailed, err.Code)
		}
	})

	t.Run("ErrDimensionOverflow", func(t *testing.T) {
		err := ErrDimensionOverflow(100000, 100000)
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrValidationFailed {
			t.Errorf("expected code %v, got %v", ErrValidationFailed, err.Code)
		}
	})

	t.Run("ErrDimensionTooLarge", func(t *testing.T) {
		err := ErrDimensionTooLarge(100000, "width", 65535)
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrValidationFailed {
			t.Errorf("expected code %v, got %v", ErrValidationFailed, err.Code)
		}
	})

	t.Run("ErrInvalidEpsilon", func(t *testing.T) {
		err := ErrInvalidEpsilon(math.NaN())
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrValidationFailed {
			t.Errorf("expected code %v, got %v", ErrValidationFailed, err.Code)
		}
	})

	t.Run("ErrInvalidChannels", func(t *testing.T) {
		err := ErrInvalidChannels(-1)
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrValidationFailed {
			t.Errorf("expected code %v, got %v", ErrValidationFailed, err.Code)
		}
	})

	t.Run("ErrPixelCountTooLarge", func(t *testing.T) {
		err := ErrPixelCountTooLarge(200000000, 100000000)
		if err == nil {
			t.Fatal("constructor returned nil")
		}
		if err.Code != ErrValidationFailed {
			t.Errorf("expected code %v, got %v", ErrValidationFailed, err.Code)
		}
	})
}

// =============================================================================
// Tests: Validation Helpers
// =============================================================================

func TestValidateBetaResult(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		beta       float64
		confidence float64
		wantErr    bool
	}{
		{"valid", 0.15, 100.0, false},
		{"nan_beta", math.NaN(), 100.0, true},
		{"inf_beta", math.Inf(1), 100.0, true},
		{"nan_confidence", 0.15, math.NaN(), true},
		{"inf_confidence", 0.15, math.Inf(-1), true},
		{"zero_values", 0.0, 0.0, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateBetaResult(tc.beta, tc.confidence)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateBetaResult(%f, %f) error=%v, wantErr=%v",
					tc.beta, tc.confidence, err, tc.wantErr)
			}
		})
	}
}

func TestValidateMessageLengthEstimate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		est     *MessageLengthEstimate
		name    string
		wantErr bool
	}{
		{nil, "nil_estimate", false},
		{&MessageLengthEstimate{
			MessageBits: 1024, MessageBytes: 128,
			UsableCoefficients: 5000, ModifiedCoefficients: 750,
			MatrixEmbeddingEfficiency: 2.0, ShrinkageProbability: 0.1,
			ModificationRate: 0.15,
		}, "valid", false},
		{&MessageLengthEstimate{MessageBits: -1}, "negative_bits", true},
		{&MessageLengthEstimate{MessageBytes: -1}, "negative_bytes", true},
		{&MessageLengthEstimate{UsableCoefficients: -1}, "negative_usable", true},
		{&MessageLengthEstimate{ModifiedCoefficients: -1}, "negative_modified", true},
		{&MessageLengthEstimate{
			MatrixEmbeddingEfficiency: math.NaN(),
		}, "nan_efficiency", true},
		{&MessageLengthEstimate{
			MatrixEmbeddingEfficiency: 2.0, ShrinkageProbability: math.Inf(1),
		}, "inf_shrinkage", true},
		{&MessageLengthEstimate{
			MatrixEmbeddingEfficiency: 2.0, ShrinkageProbability: 0.1,
			ModificationRate: math.NaN(),
		}, "nan_modification_rate", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMessageLengthEstimate(tc.est)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateMessageLengthEstimate() error=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestIsValidFloat64(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		value    float64
		expected bool
	}{
		{"normal", 1.0, true},
		{"zero", 0.0, true},
		{"negative", -1.0, true},
		{"nan", math.NaN(), false},
		{"inf", math.Inf(1), false},
		{"neg_inf", math.Inf(-1), false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := isValidFloat64(tc.value)
			if got != tc.expected {
				t.Errorf("isValidFloat64(%v) = %v, expected %v", tc.value, got, tc.expected)
			}
		})
	}
}
