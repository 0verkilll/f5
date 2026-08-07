// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"math"
)

// =============================================================================
// Error Codes
// =============================================================================

// ErrorCode represents a category of steganalysis error.
// Error codes enable programmatic error handling and i18n key mapping.
type ErrorCode int

const (
	// ErrEmptyHistogram indicates that a histogram contains no data.
	// This typically occurs when:
	//   - The image has no DCT coefficients in the analyzed range
	//   - The coefficient extraction failed silently
	//   - The histogram was not properly initialized
	ErrEmptyHistogram ErrorCode = iota + 1

	// ErrInvalidQuality indicates an invalid JPEG quality factor.
	// Valid quality factors are in the range [1, 100].
	// This error occurs when:
	//   - Quality factor is 0 or negative
	//   - Quality factor exceeds 100
	//   - Quality detection returns an implausible value
	ErrInvalidQuality

	// ErrInvalidBeta indicates an invalid modification rate (beta) value.
	// Valid beta values are in the range [0, 1].
	// This error occurs when:
	//   - Beta is negative (indicates estimation error)
	//   - Beta exceeds 1.0 (theoretically impossible)
	//   - Beta calculation produced NaN or Inf
	ErrInvalidBeta

	// ErrCalibrationFailed indicates that multi-QF calibration could not be completed.
	// This error occurs when:
	//   - No valid quality factors could be tested
	//   - All L2 distance calculations failed
	//   - The calibration histogram estimation pipeline failed
	ErrCalibrationFailed

	// ErrExtractionFailed indicates that DCT coefficient extraction failed.
	// This error occurs when:
	//   - The input is not a valid JPEG image
	//   - JPEG decoding failed
	//   - DCT coefficient access failed
	//   - Image data is corrupted
	ErrExtractionFailed

	// ErrValidationFailed indicates input validation failed.
	// This error occurs when:
	//   - Input parameters are invalid (nil, out of range, etc.)
	//   - Integer overflow would occur in dimension calculations
	//   - Buffer lengths don't match expected sizes
	ErrValidationFailed

	// ErrPanicRecovered indicates that a panic was recovered during processing.
	// This error occurs when:
	//   - An unexpected panic occurred during analysis
	//   - The panic was caught by a recovery handler
	//   - Internal state may be inconsistent
	ErrPanicRecovered

	// ErrInvalidResult indicates that computation produced invalid numeric results.
	// This error occurs when:
	//   - Beta calculation produced NaN or Inf
	//   - Confidence calculation produced NaN or Inf
	//   - Message length estimation produced negative values
	ErrInvalidResult
)

// String returns a human-readable name for the error code.
func (e ErrorCode) String() string {
	switch e {
	case ErrEmptyHistogram:
		return "ErrEmptyHistogram"
	case ErrInvalidQuality:
		return "ErrInvalidQuality"
	case ErrInvalidBeta:
		return "ErrInvalidBeta"
	case ErrCalibrationFailed:
		return "ErrCalibrationFailed"
	case ErrExtractionFailed:
		return "ErrExtractionFailed"
	case ErrValidationFailed:
		return "ErrValidationFailed"
	case ErrPanicRecovered:
		return "ErrPanicRecovered"
	case ErrInvalidResult:
		return "ErrInvalidResult"
	default:
		return "ErrUnknown"
	}
}

// =============================================================================
// Error Type
// =============================================================================

// Error represents an error from the steganalysis package.
//
// This error type provides:
//   - Structured error codes for programmatic handling
//   - Human-readable messages with i18n support
//   - Error chain support via Unwrap() for root cause analysis
//   - i18n key for localized error messages
//
// Example usage:
//
//	err := steganalysis.NewError(steganalysis.ErrEmptyHistogram, "histogram is empty")
//	if stegErr, ok := err.(*steganalysis.Error); ok {
//	    switch stegErr.Code {
//	    case steganalysis.ErrEmptyHistogram:
//	        // Handle empty histogram
//	    }
//	}
type Error struct {
	// Cause is the underlying error that caused this error, if any.
	// Used for error chain support via Unwrap().
	Cause error

	// Message is the human-readable error description.
	// This is the default English message used when no translator is configured.
	Message string

	// I18nKey is the translation key for localized error messages.
	// Keys follow the pattern: "error.<error_type>"
	// For example: "error.empty_histogram", "error.invalid_quality"
	I18nKey string

	// Code is the error category for programmatic handling.
	Code ErrorCode
}

// Error implements the error interface.
// Returns the translated message if a translator is configured,
// otherwise returns the default English message.
func (e *Error) Error() string {
	// If an i18n key is set, try to get a translated message
	if e.I18nKey != "" {
		translated := translate(e.I18nKey, e.Message)
		return translated
	}
	return e.Message
}

// Unwrap returns the underlying cause of this error.
// This enables error chain inspection using errors.Is() and errors.As().
//
// Example:
//
//	rootCause := errors.New("JPEG parse error")
//	err := steganalysis.WrapError(steganalysis.ErrExtractionFailed, "extraction failed", rootCause)
//	if errors.Is(err, rootCause) {
//	    // Handle root cause
//	}
func (e *Error) Unwrap() error {
	return e.Cause
}

// =============================================================================
// Error Constructors
// =============================================================================

// NewError creates a new Error with the given code and message.
// The i18n key is automatically derived from the error code.
//
// Parameters:
//   - code: Error category for programmatic handling
//   - message: Human-readable error description (default English)
//
// Returns:
//   - *Error: The constructed error
//
// Example:
//
//	err := NewError(ErrEmptyHistogram, "histogram contains no data")
func NewError(code ErrorCode, message string) *Error {
	return &Error{
		Code:    code,
		Message: message,
		I18nKey: codeToI18nKey(code),
	}
}

// WrapError creates a new Error that wraps an underlying error.
// This preserves the error chain for debugging and root cause analysis.
//
// Parameters:
//   - code: Error category for programmatic handling
//   - message: Human-readable error description (default English)
//   - cause: The underlying error that caused this error
//
// Returns:
//   - *Error: The constructed error with wrapped cause
//
// Example:
//
//	rootErr := jpeg.Decode(data)
//	if rootErr != nil {
//	    return WrapError(ErrExtractionFailed, "failed to decode JPEG", rootErr)
//	}
func WrapError(code ErrorCode, message string, cause error) *Error {
	return &Error{
		Code:    code,
		Message: message,
		Cause:   cause,
		I18nKey: codeToI18nKey(code),
	}
}

// codeToI18nKey converts an error code to its i18n translation key.
func codeToI18nKey(code ErrorCode) string {
	switch code {
	case ErrEmptyHistogram:
		return "error.empty_histogram"
	case ErrInvalidQuality:
		return "error.invalid_quality"
	case ErrInvalidBeta:
		return "error.invalid_beta"
	case ErrCalibrationFailed:
		return "error.calibration_failed"
	case ErrExtractionFailed:
		return "error.extraction_failed"
	case ErrValidationFailed:
		return "error.validation_failed"
	case ErrPanicRecovered:
		return "error.panic_recovered"
	case ErrInvalidResult:
		return "error.invalid_result"
	default:
		return "error.unknown"
	}
}

// =============================================================================
// Localized Error Constructors
// =============================================================================
// These functions create errors with proper i18n support. All error messages
// go through the translation system for full internationalization support.

// NewLocalizedError creates an Error using an i18n key for the message.
// The key is looked up in the translation files; if not found, defaultMsg is used.
//
// Parameters:
//   - code: Error category for programmatic handling
//   - i18nKey: Translation key (without "steganalysis." prefix)
//   - defaultMsg: Fallback message if translation is not available
//
// Returns:
//   - *Error: The constructed error with translated message
func NewLocalizedError(code ErrorCode, i18nKey, defaultMsg string) *Error {
	return &Error{
		Code:    code,
		Message: translate(i18nKey, defaultMsg),
		I18nKey: i18nKey,
	}
}

// NewLocalizedErrorf creates an Error with format arguments.
// The key is looked up in the translation files and formatted with args.
//
// Parameters:
//   - code: Error category for programmatic handling
//   - i18nKey: Translation key (without "steganalysis." prefix)
//   - defaultMsg: Fallback message format if translation is not available
//   - args: Format arguments for the message
//
// Returns:
//   - *Error: The constructed error with translated and formatted message
func NewLocalizedErrorf(code ErrorCode, i18nKey, defaultMsg string, args ...interface{}) *Error {
	return &Error{
		Code:    code,
		Message: translateWithArgs(i18nKey, defaultMsg, args...),
		I18nKey: i18nKey,
	}
}

// WrapLocalizedError wraps an underlying error with a localized message.
//
// Parameters:
//   - code: Error category for programmatic handling
//   - i18nKey: Translation key (without "steganalysis." prefix)
//   - defaultMsg: Fallback message if translation is not available
//   - cause: The underlying error that caused this error
//
// Returns:
//   - *Error: The constructed error with wrapped cause
func WrapLocalizedError(code ErrorCode, i18nKey, defaultMsg string, cause error) *Error {
	return &Error{
		Code:    code,
		Message: translate(i18nKey, defaultMsg),
		Cause:   cause,
		I18nKey: i18nKey,
	}
}

// =============================================================================
// Convenience Error Constructors
// =============================================================================
// Pre-defined error constructors for common error scenarios.
// These ensure consistent error messages across the package.

// ErrNotBaselineJPEG returns an error when JPEG is not baseline encoded.
// F5 steganalysis requires baseline JPEG (SOF0).
func ErrNotBaselineJPEG() *Error {
	return NewLocalizedError(ErrExtractionFailed, "error.not_baseline_jpeg",
		"not a baseline JPEG: F5 steganalysis requires baseline JPEG (SOF0)")
}

// ErrDecodeFailed wraps a JPEG decode error.
func ErrDecodeFailed(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "error.decode_failed", "failed to decode JPEG image", cause)
}

// ErrProgressiveTranscode wraps a failure to losslessly transcode a progressive
// JPEG to baseline before analysis.
func ErrProgressiveTranscode(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "error.progressive_transcode",
		"failed to transcode progressive JPEG to baseline", cause)
}

// ErrInvalidImageDimensions returns an error for invalid image dimensions.
func ErrInvalidImageDimensions() *Error {
	return NewLocalizedError(ErrExtractionFailed, "error.invalid_dimensions", "invalid image dimensions")
}

// ErrNilPixelData returns an error for nil pixel data.
func ErrNilPixelData() *Error {
	return NewLocalizedError(ErrExtractionFailed, "error.nil_pixel_data", "pixel data is nil")
}

// ErrInvalidDimensionsOrChannels returns an error for invalid dimensions or channels.
func ErrInvalidDimensionsOrChannels() *Error {
	return NewLocalizedError(ErrExtractionFailed, "error.invalid_dimensions_or_channels", "invalid dimensions or channels")
}

// ErrPixelLengthMismatch returns an error when pixel data length doesn't match dimensions.
func ErrPixelLengthMismatch(actual, expected, width, height int) *Error {
	return NewLocalizedErrorf(ErrExtractionFailed, "error.pixel_length_mismatch",
		"pixel data length %d doesn't match expected %d for %dx%d image",
		actual, expected, width, height)
}

// ErrQualityOutOfRange returns an error for quality factor out of range.
func ErrQualityOutOfRange() *Error {
	return NewLocalizedError(ErrInvalidQuality, "error.quality_range", "quality must be between 1 and 100")
}

// ErrEncoderQualityFailed wraps an encoder quality setting error.
func ErrEncoderQualityFailed(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "error.encoder_quality_failed", "failed to set encoder quality", cause)
}

// ErrEncodingFailed wraps a JPEG encoding error.
func ErrEncodingFailed(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "error.encoding_failed", "JPEG encoding failed", cause)
}

// ErrNilRGBPixels returns an error for nil RGB pixel data.
func ErrNilRGBPixels() *Error {
	return NewLocalizedError(ErrExtractionFailed, "error.nil_rgb_pixels", "RGB pixel data is nil")
}

// ErrNilYCbCrPixels returns an error for nil YCbCr pixel data.
func ErrNilYCbCrPixels() *Error {
	return NewLocalizedError(ErrExtractionFailed, "error.nil_ycbcr_pixels", "YCbCr pixel data is nil")
}

// ErrNegativeCropSize returns an error for negative crop size.
func ErrNegativeCropSize() *Error {
	return NewLocalizedError(ErrExtractionFailed, "error.negative_crop_size", "crop size cannot be negative")
}

// ErrCropTooLarge returns an error when crop size is too large for the image.
func ErrCropTooLarge(cropSize, width, height int) *Error {
	return NewLocalizedErrorf(ErrExtractionFailed, "error.crop_too_large",
		"crop size %d is too large for %dx%d image", cropSize, width, height)
}

// ErrMatrixKOutOfRange returns an error for matrix k parameter out of range.
func ErrMatrixKOutOfRange() *Error {
	return NewLocalizedError(ErrInvalidBeta, "error.matrix_k_range", "matrix k must be between 1 and 9")
}

// ErrNoQualityFactors returns an error when no quality factors are provided.
func ErrNoQualityFactors() *Error {
	return NewLocalizedError(ErrCalibrationFailed, "error.no_quality_factors", "no quality factors provided for calibration")
}

// ErrBetaOutOfRange returns an error for beta value out of range.
func ErrBetaOutOfRange() *Error {
	return NewLocalizedError(ErrInvalidBeta, "error.beta_out_of_range", "beta value out of range (must be 0-1)")
}

// ErrEmptyHistograms returns an error for empty histogram input.
func ErrEmptyHistograms() *Error {
	return NewLocalizedError(ErrEmptyHistogram, "error.empty_histogram", "histogram contains no data")
}

// ErrTestQualityOutOfRange returns an error for test quality out of range.
func ErrTestQualityOutOfRange() *Error {
	return NewLocalizedError(ErrInvalidQuality, "error.test_quality_out_of_range", "test quality out of range (must be 1-100)")
}

// ErrFinalQualityOutOfRange returns an error for final quality out of range.
func ErrFinalQualityOutOfRange() *Error {
	return NewLocalizedError(ErrInvalidQuality, "error.final_quality_out_of_range", "final quality out of range (must be 1-100)")
}

// ErrStegoQualityOutOfRange returns an error for stego quality out of range.
func ErrStegoQualityOutOfRange() *Error {
	return NewLocalizedError(ErrInvalidQuality, "error.stego_quality_out_of_range", "stego quality out of range (must be 1-100)")
}

// =============================================================================
// Pipeline Error Constructors
// =============================================================================

// ErrExtractStegoCoefficients wraps an error from extracting stego coefficients.
func ErrExtractStegoCoefficients(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.extract_stego_coefficients_failed",
		"failed to extract stego coefficients", cause)
}

// ErrDecodeStegoImage wraps an error from decoding stego image.
func ErrDecodeStegoImage(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.decode_stego_image_failed",
		"failed to decode stego image", cause)
}

// ErrConvertToYCbCr wraps an error from RGB to YCbCr conversion.
func ErrConvertToYCbCr(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.convert_to_ycbcr_failed",
		"failed to convert to YCbCr color space", cause)
}

// ErrCropImage wraps an error from image cropping.
func ErrCropImage(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.crop_image_failed",
		"failed to crop image", cause)
}

// ErrApplyBlur wraps an error from blur application.
func ErrApplyBlur(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.apply_blur_failed",
		"failed to apply blur filter", cause)
}

// ErrConvertToRGB wraps an error from YCbCr to RGB conversion.
func ErrConvertToRGB(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.convert_to_rgb_failed",
		"failed to convert to RGB color space", cause)
}

// ErrRecompress wraps an error from image recompression.
func ErrRecompress(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.recompress_failed",
		"failed to recompress image", cause)
}

// ErrIntermediateCompress wraps an error from intermediate compression in the
// double compression calibration pipeline. This is the compress(Q_i) step.
func ErrIntermediateCompress(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.intermediate_compress_failed",
		"failed to compress with test quality factor", cause)
}

// ErrIntermediateDecode wraps an error from decoding the intermediate JPEG in the
// double compression calibration pipeline. This is the decompress step after compress(Q_i).
func ErrIntermediateDecode(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.intermediate_decode_failed",
		"failed to decode intermediate JPEG", cause)
}

// ErrExtractCoverCoefficients wraps an error from extracting cover coefficients.
func ErrExtractCoverCoefficients(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.extract_cover_coefficients_failed",
		"failed to extract cover coefficients", cause)
}

// ErrEstimateCoverHistogram wraps an error from cover histogram estimation.
func ErrEstimateCoverHistogram(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "pipeline.estimate_cover_histogram_failed",
		"failed to estimate cover histogram", cause)
}

// ErrEstimateBeta wraps an error from beta estimation.
func ErrEstimateBeta(cause error) *Error {
	return WrapLocalizedError(ErrInvalidBeta, "pipeline.estimate_beta_failed",
		"failed to estimate beta value", cause)
}

// =============================================================================
// Validation Error Constructors
// =============================================================================

// ErrImageNil returns an error for nil image data.
func ErrImageNil() *Error {
	return NewLocalizedError(ErrExtractionFailed, "validation.image_nil", "image data is nil")
}

// ErrImageEmpty returns an error for empty image data.
func ErrImageEmpty() *Error {
	return NewLocalizedError(ErrExtractionFailed, "validation.image_empty", "image data is empty")
}

// ErrImageTooLarge returns an error when image exceeds maximum size.
func ErrImageTooLarge(size, maxSize int) *Error {
	return NewLocalizedErrorf(ErrExtractionFailed, "validation.image_too_large",
		"image size %d exceeds maximum allowed size of %d bytes", size, maxSize)
}

// ErrMissingSOI returns an error for missing SOI marker.
func ErrMissingSOI() *Error {
	return NewLocalizedError(ErrExtractionFailed, "validation.missing_soi",
		"invalid JPEG: missing SOI marker")
}

// ErrCoeffExtraction wraps a coefficient extraction error.
func ErrCoeffExtraction(cause error) *Error {
	return WrapLocalizedError(ErrExtractionFailed, "error.extraction_failed",
		"failed to extract DCT coefficients", cause)
}

// =============================================================================
// New Validation Error Constructors (Task Group 4)
// =============================================================================

// ErrImageTooSmall returns an error when image data is smaller than minimum size.
func ErrImageTooSmall(size, minSize int) *Error {
	return NewLocalizedErrorf(ErrValidationFailed, "validation.image_too_small",
		"image size %d is below minimum required size of %d bytes", size, minSize)
}

// ErrMissingEOI returns an error for missing EOI (End of Image) marker.
func ErrMissingEOI() *Error {
	return NewLocalizedError(ErrValidationFailed, "validation.missing_eoi",
		"invalid JPEG: missing EOI marker")
}

// ErrDimensionOverflow returns an error when dimension calculations would overflow.
func ErrDimensionOverflow(width, height int) *Error {
	return NewLocalizedErrorf(ErrValidationFailed, "validation.dimension_overflow",
		"dimension overflow: %d x %d would exceed maximum integer value", width, height)
}

// ErrDimensionTooLarge returns an error when a dimension exceeds the maximum.
func ErrDimensionTooLarge(value int, dimension string, maxValue int) *Error {
	return NewLocalizedErrorf(ErrValidationFailed, "validation.dimension_too_large",
		"%s dimension %d exceeds maximum allowed value of %d", dimension, value, maxValue)
}

// ErrInvalidEpsilon returns an error for invalid epsilon parameter.
func ErrInvalidEpsilon(epsilon float64) *Error {
	return NewLocalizedErrorf(ErrValidationFailed, "validation.invalid_epsilon",
		"invalid epsilon value: %v (must be finite and in range [0, 1])", epsilon)
}

// ErrInvalidChannels returns an error for invalid channel count.
func ErrInvalidChannels(channels int) *Error {
	return NewLocalizedErrorf(ErrValidationFailed, "validation.invalid_channels",
		"invalid channel count: %d (must be positive)", channels)
}

// ErrPixelCountTooLarge returns an error when total pixel count exceeds maximum.
func ErrPixelCountTooLarge(pixels, maxPixels int) *Error {
	return NewLocalizedErrorf(ErrValidationFailed, "validation.pixel_count_too_large",
		"total pixel count %d exceeds maximum allowed %d", pixels, maxPixels)
}

// ErrNilEncoder returns an error when the JPEG encoder is nil.
func ErrNilEncoder() *Error {
	return NewLocalizedError(ErrExtractionFailed, "error.nil_encoder",
		"JPEG encoder is not available")
}

// =============================================================================
// New Error Constructors (Task Group 5 - Error Handling Improvements)
// =============================================================================

// ErrInvalidConfidence returns an error for invalid confidence values (NaN/Inf).
func ErrInvalidConfidence() *Error {
	return NewLocalizedError(ErrInvalidResult, "validation.invalid_confidence",
		"confidence calculation produced invalid result (NaN or Inf)")
}

// ErrInvalidBetaValue returns an error for invalid beta values (NaN/Inf).
func ErrInvalidBetaValue() *Error {
	return NewLocalizedError(ErrInvalidResult, "validation.invalid_beta_value",
		"beta calculation produced invalid result (NaN or Inf)")
}

// ErrInvalidMessageLength returns an error for invalid message length values.
func ErrInvalidMessageLength() *Error {
	return NewLocalizedError(ErrInvalidResult, "validation.invalid_message_length",
		"message length calculation produced invalid result (negative or NaN/Inf)")
}

// ErrPanicInAnalyze returns an error when a panic is recovered in Analyze().
func ErrPanicInAnalyze() *Error {
	return NewLocalizedError(ErrPanicRecovered, "error.panic_in_analyze",
		"an unexpected error occurred during analysis")
}

// ErrPanicInDetectF5 returns an error when a panic is recovered in DetectF5().
func ErrPanicInDetectF5() *Error {
	return NewLocalizedError(ErrPanicRecovered, "error.panic_in_detect",
		"an unexpected error occurred during detection")
}

// =============================================================================
// Numeric Validation Helpers
// =============================================================================

// isValidFloat64 checks if a float64 value is valid (not NaN or Inf).
func isValidFloat64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// validateBetaResult checks if beta and confidence values are valid.
// Returns an error if either value is NaN or Inf.
func validateBetaResult(beta, confidence float64) error {
	if !isValidFloat64(beta) {
		return ErrInvalidBetaValue()
	}
	if !isValidFloat64(confidence) {
		return ErrInvalidConfidence()
	}
	return nil
}

// validateMessageLengthEstimate checks if message length values are valid.
// Returns an error if any value is negative or NaN/Inf.
func validateMessageLengthEstimate(est *MessageLengthEstimate) error {
	if est == nil {
		return nil // nil is valid (no message detected)
	}

	// Check for negative values
	if est.MessageBits < 0 || est.MessageBytes < 0 ||
		est.UsableCoefficients < 0 || est.ModifiedCoefficients < 0 {
		return ErrInvalidMessageLength()
	}

	// Check for NaN/Inf in float64 fields
	if !isValidFloat64(est.MatrixEmbeddingEfficiency) ||
		!isValidFloat64(est.ShrinkageProbability) ||
		!isValidFloat64(est.ModificationRate) {
		return ErrInvalidMessageLength()
	}

	return nil
}
