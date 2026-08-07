// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// =============================================================================
// JSON Float Serialization
// =============================================================================

// jsonFloat64 is a float64 that always marshals with a decimal point so that
// Dart's json.decode() treats the value as double rather than int. Go's
// encoding/json encodes float64(0) as the bare token "0", which Dart parses
// as int; this type forces "0.0" instead.
type jsonFloat64 float64

// MarshalJSON emits a JSON number that always contains '.' or 'e' so that
// JSON parsers with strict int/double type separation (e.g. Dart's json.decode)
// treat the value as a floating-point number, never as an integer.
//
// Special cases:
//   - NaN and ±Inf are not valid JSON numbers — they are replaced with 0.0.
//   - Finite values are formatted with strconv.FormatFloat format 'f', prec=-1
//     (shortest representation), then ".0" is appended when the result contains
//     neither '.' nor 'e'/'E'.
func (f jsonFloat64) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return []byte("0.0"), nil
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
}

// =============================================================================
// Security Limits
// =============================================================================

// Security limits to prevent resource exhaustion attacks.
// These constants define hard limits on input parameters to protect against
// malicious or accidental resource exhaustion when processing untrusted input.
const (
	// MaxImageSize is the maximum allowed image data size in bytes.
	// This prevents memory exhaustion attacks when processing untrusted JPEG files.
	//
	// Rationale:
	//   - 100MB allows for very large JPEG files (most are under 20MB)
	//   - Prevents OOM attacks from malicious size claims
	//   - Users requiring larger images should process in chunks or use streaming
	//
	// If image data exceeds this limit, analysis functions return an error.
	MaxImageSize = 100 * 1024 * 1024 // 100 MB

	// MaxHistogramRange defines the maximum DCT coefficient value range for histograms.
	// The Fridrich attack focuses on coefficients in the range [-5, +5], but we allow
	// a wider range for edge cases and alternative analysis methods.
	//
	// Rationale:
	//   - DCT coefficients are typically small integers after quantization
	//   - Values outside [-1024, +1024] are extremely rare in normal images
	//   - Limiting range prevents memory exhaustion from sparse histogram attacks
	//
	// Coefficients outside this range are ignored in histogram building.
	MaxHistogramRange = 1024

	// MaxQualityFactor is the maximum JPEG quality factor (standard range).
	// Quality factors range from 1 (worst) to 100 (best).
	MaxQualityFactor = 100

	// MinQualityFactor is the minimum JPEG quality factor (standard range).
	MinQualityFactor = 1

	// DefaultBetaThreshold is the default threshold for classifying images as clean.
	// Images with beta below this threshold are considered clean (no steganographic content).
	//
	// Rationale:
	//   - Value 0.125 from Fridrich paper for 10^-8 false positive rate
	//   - Lower values are more conservative (fewer false positives, more false negatives)
	//   - Higher values are more aggressive (more false positives, fewer false negatives)
	DefaultBetaThreshold = 0.125
)

// =============================================================================
// Algorithm Constants (Fridrich et al. Paper)
// =============================================================================

// These constants define the parameters for the Fridrich steganalysis attack.
// Reference: J. Fridrich, M. Goljan, D. Hogea, "Steganalysis of JPEG Images:
// Breaking the F5 Algorithm," Information Hiding 2002, LNCS 2578, pp. 310-323,
// Springer-Verlag, 2002.
const (
	// DefaultCropPixels is the number of pixels to crop from each edge.
	// The crop breaks the 8x8 DCT block alignment, removing quantization artifacts
	// that would otherwise bias the histogram estimation.
	//
	// From Section 3.2: "We first decompress the stego-image to the spatial domain,
	// then crop the image by 4 pixels..."
	DefaultCropPixels = 4

	// DefaultBlurEpsilon is the blur strength for the 3x3 low-pass filter.
	// The blur reduces discontinuities at block boundaries after cropping.
	//
	// From Section 3.2: "We have experimented with several spatial blocking-removing
	// algorithms, but the best results were obtained using a simple uniform blurring
	// operation with a 3x3 kernel B, B22=1-4e, B21 = B23 = B12 = B32 = e"
	//
	// Small epsilon (0.01) provides mild smoothing without excessive blurring.
	DefaultBlurEpsilon = 0.01

	// CoeffRangeMin is the minimum DCT coefficient value analyzed in histograms.
	// The Fridrich attack focuses on small coefficient values where F5 modifications
	// are most concentrated.
	//
	// From Section 3.1: The analysis uses histogram values h(d) for d = 0, 1, 2, ...
	// and we limit to [-5, +5] for computational efficiency.
	CoeffRangeMin = -5

	// CoeffRangeMax is the maximum DCT coefficient value analyzed in histograms.
	CoeffRangeMax = 5

	// DoubleCompressionThreshold is the quality factor difference that indicates
	// double compression. If the best calibration quality differs from the detected
	// quality by this amount or more, the image is likely double-compressed.
	//
	// From Section 4: "If best quality differs from stego quality by at least 3,
	// it's likely double-compressed"
	DoubleCompressionThreshold = 3

	// NumLowFrequencyModes is the number of DCT frequency modes used in analysis.
	// The Fridrich attack uses modes (1,2), (2,1), and (2,2) where F5 modifications
	// are most concentrated.
	//
	// From Section 3.1: "The final value of the parameter beta is calculated as an
	// average over selected low-frequency DCT coefficients (k, l) in {(1,2),(2,1),(2,2)}"
	NumLowFrequencyModes = 3

	// FrequencyBandMode12 is the frequency band index for the Fridrich paper's
	// mode (1,2) — the first horizontal AC coefficient. The paper uses 1-indexed
	// (k,l) notation where (1,1) is the DC coefficient, so paper mode (1,2)
	// corresponds to 0-indexed array position (0,1).
	// FrequencyBand = row*8 + col = 0*8 + 1 = 1
	FrequencyBandMode12 = 1

	// FrequencyBandMode21 is the frequency band index for the Fridrich paper's
	// mode (2,1) — the first vertical AC coefficient. 0-indexed position (1,0).
	// FrequencyBand = 1*8 + 0 = 8
	FrequencyBandMode21 = 8

	// FrequencyBandMode22 is the frequency band index for the Fridrich paper's
	// mode (2,2) — the first diagonal AC coefficient. 0-indexed position (1,1).
	// FrequencyBand = 1*8 + 1 = 9
	FrequencyBandMode22 = 9

	// BetaVarianceCVThreshold is the coefficient of variation threshold above
	// which per-mode beta estimates are considered high-variance. When the CV
	// exceeds this threshold, the message length estimator uses the minimum
	// per-mode beta instead of the average to reduce overestimation.
	//
	// For well-calibrated photographic images, per-mode betas typically agree
	// within CV < 0.15. A CV > 0.30 indicates significant disagreement,
	// suggesting calibration inaccuracy (common in cartoons, illustrations).
	BetaVarianceCVThreshold = 0.30
)

// =============================================================================
// Quality Reliability Constants
// =============================================================================

// Quality reliability boundaries based on the Fridrich paper and empirical
// testing across the full Q=1-100 range. These define the quality factor
// thresholds where detection accuracy changes significantly.
//
// Empirical validation (TestPaperValidation_FullQualityRange):
//   - Q=1-32:  F5 embedding fails -- too few non-zero AC coefficients
//   - Q=33-59: Detection works, accuracy reduced (paper says Q<60 problematic)
//   - Q=60-91: 100% detection, all within +/-0.15 beta tolerance
//   - Q=92-100: Detection degrades, calibration fails for most images
const (
	// QualityInsufficientMax is the maximum quality where F5 embedding is
	// impossible due to insufficient non-zero AC coefficients. At Q<=32,
	// aggressive quantization zeros out nearly all AC coefficients.
	QualityInsufficientMax = 32

	// QualityDegradedMin is the minimum quality for the degraded detection range.
	// Detection works at Q=33-59 but with reduced accuracy compared to the
	// paper's validated range.
	QualityDegradedMin = 33

	// QualityOptimalMin is the minimum quality for reliable detection.
	// The Fridrich paper validates detection accuracy for Q>=60.
	QualityOptimalMin = 60

	// QualityOptimalMax is the maximum quality for reliable detection.
	// Above this, near-lossless quantization makes the low-frequency DCT
	// histograms so sparse that the crop-and-recompress cover estimate is
	// dominated by quantization noise — it over-produces |1| coefficients and
	// the β estimate saturates. This was lowered from 91 to 88 after a
	// confirmed F5 stego at Q=91 (true β≈0.04) saturated to β≈1.2: empirically
	// Q≈89+ is not reliable, so it must not be rated "optimal".
	QualityOptimalMax = 88

	// QualityUnreliableMin is the minimum quality where the cover-histogram
	// estimate becomes unreliable (sparse high-frequency histograms; small
	// quantization steps). At and above this the statistical signal is
	// insufficient for accurate estimation.
	QualityUnreliableMin = 89
)

// =============================================================================
// Detection Verdict
// =============================================================================

// Verdict is the tri-state classification of an analyzed image. Unlike the
// boolean IsClean it distinguishes a confident "clean" and a confident
// "stego detected" from the INCONCLUSIVE case, where the Fridrich cover-
// histogram reconstruction diverged (saturated β, implausibly-high β, or a
// quality factor outside the method's reliable range) and the headline number
// cannot be trusted in either direction.
//
// This distinction is the difference between a court-defensible result and a
// false accusation: the vast majority of clean web images (re-saved, high-Q,
// small, or resized) trip the reconstruction, and reporting that as "stego
// detected" is the dominant false-positive source. Inconclusive says "this
// method cannot decide for this image", which is the honest answer.
type Verdict string

const (
	// VerdictClean means β is confidently below the detection threshold and the
	// reconstruction was reliable. No F5 payload indicated.
	VerdictClean Verdict = "clean"

	// VerdictStego means β is at/above the detection threshold AND the cover-
	// histogram reconstruction was reliable (not saturated, β ≤ MaxPlausibleF5Beta,
	// quality in the reliable range). This is the only verdict that asserts a
	// hidden payload.
	VerdictStego Verdict = "stego_detected"

	// VerdictInconclusive means the reconstruction is untrustworthy for this
	// image, so neither "clean" nor "detected" can be asserted. Causes: raw β
	// saturated outside [0,1]; β above the F5 full-capacity ceiling
	// (MaxPlausibleF5Beta); or a quality factor outside the method's reliable
	// range (Q≤32, Q>88, or undetected). The reason is recorded in
	// AnalysisResult.InconclusiveReason and the Warnings list.
	VerdictInconclusive Verdict = "inconclusive"
)

// =============================================================================
// DCT Mode Types
// =============================================================================

// DCTMode represents a DCT frequency mode identifier.
// The mode is represented as "row,col" (e.g., "1,2", "2,1", "2,2").
//
// Using a typed string instead of raw string provides:
//   - Type safety: prevents accidental use of arbitrary strings
//   - Self-documentation: clarifies the expected format
//   - Tooling support: IDE autocompletion for mode constants
//
// The Fridrich attack uses three low-frequency modes where F5 modifications
// are most concentrated.
type DCTMode string

// DCT frequency mode constants used in the Fridrich steganalysis attack.
// These represent positions in the 8x8 DCT block: (row, col).
//
// The attack focuses on low-frequency AC coefficients where F5 modifications
// have the strongest statistical signature.
const (
	// Mode12 is the Fridrich paper's mode (1,2) — first horizontal AC.
	// Paper uses 1-indexed (k,l); 0-indexed array position (0,1), band = 1.
	Mode12 DCTMode = "1,2"

	// Mode21 is the Fridrich paper's mode (2,1) — first vertical AC.
	// 0-indexed array position (1,0), band = 8.
	Mode21 DCTMode = "2,1"

	// Mode22 is the Fridrich paper's mode (2,2) — first diagonal AC.
	// 0-indexed array position (1,1), band = 9.
	Mode22 DCTMode = "2,2"
)

// AllModes returns all DCT modes used in the Fridrich analysis.
// This is useful for iterating over modes in a consistent order.
func AllModes() []DCTMode {
	return []DCTMode{Mode12, Mode21, Mode22}
}

// FrequencyBandToMode maps a frequency band index to its DCT mode.
// Returns an empty string if the band doesn't correspond to a known mode.
func FrequencyBandToMode(band int) DCTMode {
	switch band {
	case FrequencyBandMode12:
		return Mode12
	case FrequencyBandMode21:
		return Mode21
	case FrequencyBandMode22:
		return Mode22
	default:
		return ""
	}
}

// =============================================================================
// DCT Coefficient Types
// =============================================================================

// DCTHistogram represents a histogram of DCT coefficient values for a specific
// frequency band and color component.
//
// The histogram counts how many coefficients have each integer value within the
// analysis range. The Fridrich attack typically analyzes values in [-5, +5].
//
// JSON serialization is supported for interoperability with external tools.
type DCTHistogram struct {
	// Counts maps DCT coefficient values to their occurrence count.
	// Key: coefficient value (e.g., -5 to +5)
	// Value: number of coefficients with that value
	//
	// Note: Reading from a nil Counts map returns 0 (Go map semantics).
	Counts map[int]int `json:"counts"`

	// Component indicates which color component this histogram represents.
	// 0 = Y (luminance), 1 = Cb (blue chrominance), 2 = Cr (red chrominance)
	//
	// The Fridrich attack focuses on the luminance component (Y = 0) because
	// F5 steganography only modifies luminance coefficients.
	Component int `json:"component"`

	// FrequencyBand encodes the DCT frequency position as row*8 + col using
	// 0-indexed (row, col) in the 8x8 DCT block. Examples:
	//   - (0,0) = DC coefficient, FrequencyBand = 0
	//   - (0,1) = paper mode (1,2), FrequencyBand = 1  (first horizontal AC)
	//   - (1,0) = paper mode (2,1), FrequencyBand = 8  (first vertical AC)
	//   - (1,1) = paper mode (2,2), FrequencyBand = 9  (first diagonal AC)
	//
	// The Fridrich attack uses paper modes (1,2), (2,1), and (2,2) — the three
	// lowest AC frequencies — where the statistical signal of F5 modifications
	// is strongest. Paper notation is 1-indexed; this field uses 0-indexed.
	FrequencyBand int `json:"frequency_band"`
}

// DCTCoefficient represents a single DCT coefficient with its position information.
//
// This struct carries the coefficient value along with its location in the
// DCT block structure, enabling per-frequency-mode analysis.
//
// JSON serialization is supported for interoperability with external tools.
type DCTCoefficient struct {
	// Row is the row position in the 8x8 DCT block (0-7).
	// Row 0 contains the DC coefficient (at col 0) and low-frequency AC coefficients.
	Row int `json:"row"`

	// Col is the column position in the 8x8 DCT block (0-7).
	// Col 0 contains the DC coefficient (at row 0) and low-frequency AC coefficients.
	Col int `json:"col"`

	// Component indicates which color component this coefficient belongs to.
	// 0 = Y (luminance), 1 = Cb (blue chrominance), 2 = Cr (red chrominance)
	Component int `json:"component"`

	// Value is the quantized DCT coefficient value.
	// Typical range after quantization: [-1024, +1024] for most images.
	// F5 modifications affect only non-zero AC coefficients.
	Value int16 `json:"value"`
}

// =============================================================================
// Quality Reliability Types
// =============================================================================

// QualityReliability indicates how reliable the analysis results are based on
// the detected JPEG quality factor. The Fridrich steganalysis method's accuracy
// depends heavily on quality factor because the crop-and-recompress calibration
// requires sufficient quantization to produce distinguishable histograms.
//
// The reliability tiers are based on the Fridrich paper's observations and
// empirical testing across Q=1-100.
type QualityReliability string

const (
	// ReliabilityOptimal indicates the quality factor is within the paper's
	// validated working range (Q=60-91). Detection and beta estimation are
	// reliable at these quality levels.
	ReliabilityOptimal QualityReliability = "optimal"

	// ReliabilityDegraded indicates the quality factor is below the paper's
	// recommended range (Q=33-59). Detection works but with reduced accuracy.
	// The paper notes that quality factors below 60 produce less accurate results.
	ReliabilityDegraded QualityReliability = "degraded"

	// ReliabilityUnreliable indicates the quality factor is too high for
	// reliable calibration (Q=92-100). Near-lossless quantization means the
	// crop-and-recompress pipeline cannot effectively distinguish stego
	// histograms from cover histograms.
	ReliabilityUnreliable QualityReliability = "unreliable"

	// ReliabilityInsufficient indicates the quality factor is too low for
	// F5 steganography to function (Q=1-32). At these quality levels,
	// aggressive quantization zeros out nearly all AC coefficients, leaving
	// insufficient capacity for embedding.
	ReliabilityInsufficient QualityReliability = "insufficient"

	// ReliabilityUnknown indicates the quality factor could not be determined
	// (Q=0 from quality detection). Results should be treated with caution.
	ReliabilityUnknown QualityReliability = "unknown"
)

// WarningCode categorizes analysis warnings for programmatic handling.
// Callers can filter or act on specific warning codes without parsing messages.
type WarningCode string

const (
	// WarningQualityLow indicates the quality factor is below the recommended
	// range, resulting in degraded detection accuracy.
	WarningQualityLow WarningCode = "quality_low"

	// WarningQualityVeryLow indicates the quality factor is far below the
	// recommended range, resulting in significantly degraded accuracy.
	WarningQualityVeryLow WarningCode = "quality_very_low"

	// WarningQualityHigh indicates the quality factor is too high for reliable
	// calibration. Near-lossless compression limits the statistical signal.
	WarningQualityHigh WarningCode = "quality_high"

	// WarningInsufficientCoefficients indicates the quality factor is so low
	// that there are insufficient non-zero AC coefficients for meaningful analysis.
	WarningInsufficientCoefficients WarningCode = "insufficient_coefficients"

	// WarningQualityUnknown indicates the quality factor could not be determined.
	// Results should be treated with caution when quality detection fails.
	WarningQualityUnknown WarningCode = "quality_unknown"

	// WarningHighBetaVariance indicates that per-mode beta estimates show high
	// variance (coefficient of variation > threshold). This suggests the
	// crop-and-recompress calibration may be inaccurate, often occurring with
	// non-photographic images (cartoons, illustrations). When this warning is
	// present, the message length estimate uses the minimum per-mode beta
	// instead of the average for improved accuracy.
	WarningHighBetaVariance WarningCode = "high_beta_variance"

	// WarningBetaSaturated indicates that the unclamped β estimate fell
	// outside [0, 1] before the public-facing clamp was applied. This
	// signals that the cover-image histogram reconstruction has diverged
	// (typical on small images, very high quality factors, or double JPEG
	// compression) and the headline message-length estimate is unreliable.
	// The underlying RawBeta is exposed via the analyzer's debug logging.
	WarningBetaSaturated WarningCode = "beta_saturated"

	// WarningAutoMatrixKNotConsistent indicates that auto-k inference per
	// Fridrich §3.3 found no self-consistent k — none of k=1..8 satisfies
	// "F5's own optimal-k rule would have picked this k for the implied
	// message size." Usually co-occurs with WarningBetaSaturated; the
	// per-k candidate list is still populated for manual inspection.
	WarningAutoMatrixKNotConsistent WarningCode = "auto_matrix_k_not_consistent"

	// WarningDoubleCompression indicates that the §4 multi-quality calibrator
	// (enabled via WithQualityFactors) found the best-fitting primary quality
	// factor differs significantly from the stego quality, i.e. the cover was
	// JPEG-compressed before F5 recompressed it. The headline β is the
	// calibrated estimate; see Calibration for the per-Q L2 distances.
	WarningDoubleCompression WarningCode = "double_compression"

	// WarningBetaImplausiblyHigh indicates the estimated β exceeds the F5
	// full-capacity ceiling (~0.5; see MaxPlausibleF5Beta). No genuine F5 embed
	// modifies that fraction of coefficients, so the value means the cover-
	// histogram reconstruction diverged for this image — the headline message
	// length and k are suppressed and only the per-k candidate hypothesis space
	// is published. Common on small, high-quality, or app-resized carriers
	// (e.g. PixelKnot output) where the Fridrich crop estimate breaks down.
	WarningBetaImplausiblyHigh WarningCode = "beta_implausibly_high"

	// WarningInconclusive indicates the overall verdict is VerdictInconclusive:
	// the cover-histogram reconstruction diverged or the quality factor is
	// outside the reliable range, so neither "clean" nor "stego detected" can be
	// asserted for this image. The specific cause is in
	// AnalysisResult.InconclusiveReason. This is the honest, court-defensible
	// outcome for images the Fridrich method cannot resolve — most clean web
	// images (re-saved / high-Q / small / resized) land here rather than being
	// falsely reported as stego.
	WarningInconclusive WarningCode = "inconclusive"

	// WarningLowBetaFloor indicates the estimated β sits at/below the Fridrich
	// method's intrinsic noise floor (~0.05 at the default 4-px crop). Below
	// the floor the cover-histogram reconstruction error dominates the signal,
	// so the message-length and matrix-k numbers — though reported — are not
	// reliable. Raise β above the floor (larger payloads) or treat the figures
	// as an upper-bounded guess. See MessageLengthEstimate.BelowReliableFloor.
	WarningLowBetaFloor WarningCode = "low_beta_floor"
)

// Warning represents a non-fatal issue detected during analysis.
// Warnings inform callers about conditions that may affect result reliability
// without preventing the analysis from completing.
type Warning struct {
	// Code categorizes the warning for programmatic handling.
	Code WarningCode `json:"code"`

	// Message provides a human-readable description of the warning.
	// Messages support i18n when a translator is configured.
	Message string `json:"message"`
}

// =============================================================================
// Analysis Result Types
// =============================================================================

// BetaEstimationResult contains the results of beta (modification rate) estimation.
//
// Beta represents the fraction of DCT coefficients modified by steganography.
// A clean image has beta near 0, while a steganographic image has beta > 0.
//
// JSON serialization is supported for reporting and interoperability.
type BetaEstimationResult struct {
	// PerModeBetas contains the beta estimate for each DCT frequency mode.
	// Key format: "row,col" (e.g., "1,2", "2,1", "2,2")
	// Value: beta estimate for that mode
	//
	// Per-mode analysis is more sensitive than aggregate analysis because
	// F5 modifications are concentrated in specific frequency bands.
	//
	// Note: Reading from a nil PerModeBetas map returns 0 (Go map semantics).
	PerModeBetas map[string]float64 `json:"per_mode_betas"`

	// PerModeRawBetas mirrors PerModeBetas but holds the unclamped values
	// per DCT mode. Useful for diagnosing which mode is driving saturation.
	PerModeRawBetas map[string]float64 `json:"per_mode_raw_betas,omitempty"`

	// Beta is the overall estimated modification rate in range [0, 1].
	// This is the average of valid per-mode betas.
	//
	// Interpretation:
	//   - Beta = 0: No modifications detected (clean image)
	//   - Beta = 0.1: ~10% of usable coefficients were modified
	//   - Beta = 0.5: ~50% of usable coefficients were modified
	//   - Beta = 1.0: Maximum theoretical modification rate
	Beta float64 `json:"beta"`

	// Confidence indicates the reliability of the beta estimate.
	// Higher values indicate more reliable estimates.
	// Based on the denominator magnitude in the least-squares formula.
	Confidence float64 `json:"confidence"`

	// MinBeta is the minimum of positive per-mode betas.
	// When per-mode beta variance is high (BetaCV > BetaVarianceCVThreshold),
	// MinBeta may be more accurate than the averaged Beta for message length
	// estimation, especially for non-photographic images (cartoons, illustrations).
	MinBeta float64 `json:"min_beta"`

	// BetaCV is the coefficient of variation (std/mean) of positive per-mode betas.
	// A high CV (>0.30) indicates that the per-mode betas disagree significantly,
	// suggesting the crop-and-recompress calibration may be inaccurate.
	// This typically occurs with non-photographic images.
	BetaCV float64 `json:"beta_cv"`

	// RawBeta is the unclamped estimator output before the [0, 1] clamp
	// applied to Beta. Values outside [0, 1] indicate the cover-image
	// histogram reconstruction has diverged — typically caused by small
	// images, very high quality factors (Q > 91), or double JPEG
	// compression. When RawBeta differs substantially from Beta, the
	// downstream message-length estimate is unreliable; check Saturated
	// before trusting it.
	RawBeta float64 `json:"raw_beta"`

	// IsClean indicates whether the image is classified as clean (no steganography).
	// True if Beta < threshold (default threshold: 0.125 from Fridrich paper).
	IsClean bool `json:"is_clean"`

	// Saturated reports whether the RawBeta fell outside [0, 1] before the
	// public clamp. True is a strong signal that downstream estimates
	// (message length, k inference) are unreliable for this image.
	Saturated bool `json:"saturated"`
}

// CalibrationResult contains the results of multi-quality-factor calibration.
//
// Calibration is necessary for double-compressed images where the original
// quality factor differs from the current quality factor.
//
// JSON serialization is supported for reporting and interoperability.
type CalibrationResult struct {
	// QualityDistances maps each tested quality factor to its L2 distance.
	// Lower distance indicates better fit.
	//
	// Note: Reading from a nil QualityDistances map returns 0 (Go map semantics).
	QualityDistances map[int]float64 `json:"quality_distances"`

	// BestQuality is the quality factor that produced the best (lowest) L2 distance.
	// This may differ from the detected quality if the image was double-compressed.
	BestQuality int `json:"best_quality"`

	// CalibratedBeta is the beta estimate using the best quality factor.
	// This is typically more accurate than UncalibratedBeta for double-compressed images.
	CalibratedBeta float64 `json:"calibrated_beta"`

	// UncalibratedBeta is the beta estimate assuming single compression.
	// This uses only the detected quality factor without calibration.
	UncalibratedBeta float64 `json:"uncalibrated_beta"`

	// Confidence indicates the reliability of the calibration.
	// Based on the separation between best and second-best distances.
	Confidence float64 `json:"confidence"`

	// IsDoubleCompressed indicates if double compression was detected.
	// True if BestQuality differs from the detected quality by at least DoubleCompressionThreshold (3).
	IsDoubleCompressed bool `json:"is_double_compressed"`
}

// MessageLengthEstimate contains the estimated hidden message size.
//
// This estimate is based on the modification rate (beta), matrix embedding
// efficiency, and shrinkage probability.
//
// JSON serialization is supported for reporting and interoperability.
type MessageLengthEstimate struct {
	// Candidates holds per-k message-size hypotheses produced when the
	// caller used WithAutoMatrixK. Each element mirrors the headline
	// fields above for one candidate k value, plus a SelfConsistent flag
	// indicating whether F5's own optimal-k selection algorithm would
	// pick that k for the predicted message size. Nil when auto-k mode
	// is not enabled.
	Candidates []MatrixKCandidate `json:"candidates,omitempty"`

	// MessageBits is the estimated total bit length from Fridrich §3.3:
	// M̂ = W(k) · β · (P − h(1)). The F5 header (32 bits — encrypted k
	// and message length, Westfeld 2001 §3) is embedded via direct
	// coefficient modification, not matrix encoding, but its modifications
	// are indistinguishably counted in β, so M̂ may be slightly inflated.
	// Use this to validate against the paper formula or against capacity;
	// use PayloadBits for the user-visible plaintext length.
	MessageBits int `json:"message_bits"`

	// MessageBytes = MessageBits / 8. Includes header.
	MessageBytes int `json:"message_bytes"`

	// PayloadBits is the user-visible plaintext bit length: MessageBits
	// minus the 32-bit F5 header. Use this when comparing the estimate
	// against a known plaintext file size. Clamped to zero when M < 32.
	PayloadBits int `json:"payload_bits"`

	// PayloadBytes = PayloadBits / 8. Excludes header.
	PayloadBytes int `json:"payload_bytes"`

	// UsableCoefficients is the total number of non-zero coefficients.
	// These are the coefficients that can potentially carry hidden data.
	UsableCoefficients int `json:"usable_coefficients"`

	// ModifiedCoefficients is the estimated number of coefficients that were modified.
	// Calculated as: ModificationRate × UsableCoefficients × (1 − ShrinkageProbability)
	ModifiedCoefficients int `json:"modified_coefficients"`

	// MatrixEmbeddingK is the matrix embedding parameter k used in the estimate
	// (valid F5 range 1–7). A value of 0 means UNDETERMINED: β diverged or
	// saturated for this image, so there is no reliable k or message length —
	// MessageBits/Bytes and PayloadBits/Bytes are 0 and BelowReliableFloor is
	// true. Inspect Candidates for the per-k hypothesis space in that case. Do
	// not treat k=0 as "no matrix encoding"; treat it as "not recoverable."
	MatrixEmbeddingK int `json:"matrix_embedding_k"`

	// MatrixEmbeddingEfficiency is W(k) = k * 2^k / (2^k - 1).
	// This represents how many bits are embedded per coefficient modification.
	MatrixEmbeddingEfficiency float64 `json:"matrix_embedding_efficiency"`

	// ShrinkageProbability is the estimated probability that a modified coefficient
	// "shrinks" to zero. This happens when a coefficient with value +/-1 is modified.
	ShrinkageProbability float64 `json:"shrinkage_probability"`

	// ModificationRate is the beta value used for this estimate.
	ModificationRate float64 `json:"modification_rate"`

	// ReliableFloor is the β value below which this estimate is considered
	// unreliable: the Fridrich cover-histogram reconstruction error (the
	// "phantom β floor", ~0.05 at the default 4-px crop, lower with
	// WithCoverCrop(1)) dominates the true modification signal. It is a
	// property of the crop setting, not the image.
	ReliableFloor float64 `json:"reliable_floor"`

	// BelowReliableFloor is true when ModificationRate ≤ ReliableFloor. When
	// set, MessageBits/Bytes, PayloadBits/Bytes and MatrixEmbeddingK are still
	// populated but should be treated as an order-of-magnitude guess, not a
	// trustworthy figure — the same condition raises WarningLowBetaFloor. This
	// is the honest signal for "β is too small for this method to resolve a
	// length or k," which otherwise manifests as a confidently-wrong number.
	BelowReliableFloor bool `json:"below_reliable_floor"`
}

// MatrixKCandidate is a per-k message-size hypothesis emitted when running
// in auto-k mode. Compare candidates by SelfConsistent (Fridrich §3.3:
// embed-side and analysis-side agree on this k) and FitsCapacity (the
// cover image actually has enough usable coefficients for the predicted
// message at this k).
type MatrixKCandidate struct {
	K                    int  `json:"k"`
	MessageBits          int  `json:"message_bits"`
	MessageBytes         int  `json:"message_bytes"`
	PayloadBits          int  `json:"payload_bits"`
	PayloadBytes         int  `json:"payload_bytes"`
	ModifiedCoefficients int  `json:"modified_coefficients"`
	SelfConsistent       bool `json:"self_consistent"`
	FitsCapacity         bool `json:"fits_capacity"`
}

// AnalysisResult contains the complete results of F5 steganalysis.
//
// This is the primary result type returned by the high-level Analyze() function.
// It combines results from beta estimation, message length estimation, and
// quality detection into a single comprehensive report.
//
// JSON serialization is supported for reporting and interoperability.
type AnalysisResult struct {
	// MessageLength is the estimated hidden message size, if detected.
	// Nil if the image is classified as clean.
	MessageLength *MessageLengthEstimate `json:"message_length,omitempty"`

	// PerModeBetas contains the beta estimate for each DCT frequency mode.
	// Useful for detailed analysis and debugging.
	PerModeBetas map[string]float64 `json:"per_mode_betas,omitempty"`

	// Calibration contains calibration results if multi-QF analysis was performed.
	// Nil if single-QF analysis was used.
	Calibration *CalibrationResult `json:"calibration,omitempty"`

	// Signatures holds the structural detection signatures (JPEG format, chroma
	// subsampling, James/f5.jar marker fingerprints, quantization tables,
	// embedding capacity) for the analyzed image. These are independent of the
	// statistical Beta estimate and together describe whether the image is a
	// plausible F5 carrier and what encoder produced it. Nil if signature
	// analysis could not run.
	Signatures *SignatureReport `json:"signatures,omitempty"`

	// QualityReliability indicates how reliable the analysis results are based
	// on the detected JPEG quality factor. The Fridrich method works best at
	// Q=60-91; results outside this range should be interpreted with caution.
	QualityReliability QualityReliability `json:"quality_reliability"`

	// Verdict is the tri-state classification: VerdictClean, VerdictStego, or
	// VerdictInconclusive. This is the field court-defensible callers should
	// branch on. A hidden payload is asserted ONLY by VerdictStego;
	// VerdictInconclusive means the method could not decide for this image (the
	// reconstruction diverged or quality is out of range) and must never be
	// reported as a detection.
	Verdict Verdict `json:"verdict"`

	// InconclusiveReason is a short human-readable explanation populated only
	// when Inconclusive is true (e.g. "beta saturated", "beta above F5
	// capacity ceiling", "quality factor out of reliable range"). Empty
	// otherwise.
	InconclusiveReason string `json:"inconclusive_reason,omitempty"`

	// Warnings contains non-fatal issues detected during analysis that may
	// affect result reliability. Empty when quality is in the optimal range
	// and no issues are detected.
	Warnings []Warning `json:"warnings,omitempty"`

	// Beta is the estimated modification rate in range [0, 1].
	// Higher values indicate more steganographic content.
	Beta float64 `json:"beta"`

	// RawBeta is the unclamped β estimate before the [0, 1] clamp. Values
	// outside [0, 1] indicate the cover-image histogram reconstruction has
	// diverged (small images, very high quality factors, double JPEG
	// compression). When RawBeta differs substantially from Beta, the
	// downstream message-length estimate is unreliable; check Saturated
	// before trusting it.
	RawBeta float64 `json:"raw_beta"`

	// Confidence indicates the overall reliability of the analysis in [0.0, 1.0].
	// Derived from the least-squares denominator magnitude (normalized via log10)
	// and scaled by quality reliability (full confidence only for Q=60-91).
	Confidence float64 `json:"confidence"`

	// Quality is the detected JPEG compression quality factor (1-100).
	Quality int `json:"quality"`

	// Saturated reports whether the RawBeta fell outside [0, 1] before the
	// public clamp. True is a strong signal that downstream estimates
	// (message length, k inference) are unreliable for this image.
	Saturated bool `json:"saturated"`

	// IsClean indicates whether the image is classified as clean.
	// True only when Verdict == VerdictClean (β below threshold AND the
	// reconstruction was reliable). False for both VerdictStego and
	// VerdictInconclusive — so a false IsClean no longer implies "stego". Use
	// Verdict for the three-way distinction; treat IsClean as "confidently
	// clean" only.
	IsClean bool `json:"is_clean"`

	// Inconclusive is a convenience boolean equal to (Verdict ==
	// VerdictInconclusive). When true, Beta / MessageLength / k are unreliable
	// and InconclusiveReason explains why.
	Inconclusive bool `json:"inconclusive"`
}

// =============================================================================
// Numeric Helpers (Exported for sub-package use)
// =============================================================================

// ClampFloat64 constrains a float64 value to the range [minVal, maxVal].
// This is used throughout the package and its sub-packages to ensure values
// stay within valid bounds.
//
// Parameters:
//   - v: Value to clamp
//   - minVal: Minimum allowed value
//   - maxVal: Maximum allowed value
//
// Returns:
//   - The value clamped to [minVal, maxVal]
func ClampFloat64(v, minVal, maxVal float64) float64 {
	// NaN compares false against everything, so guard it explicitly and collapse
	// to minVal — otherwise a NaN would slip through both bounds unchanged and
	// poison downstream β/confidence arithmetic.
	if math.IsNaN(v) {
		return minVal
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

// ClampBeta is a specialized clamp for beta values (modification rate).
// Beta must be in range [0.0, 1.0] as it represents a probability/rate.
//
// Parameters:
//   - beta: Beta value to clamp
//
// Returns:
//   - Beta clamped to [0.0, 1.0]
func ClampBeta(beta float64) float64 {
	return ClampFloat64(beta, 0.0, 1.0)
}

// ClampShrinkage is a specialized clamp for shrinkage probability.
// Shrinkage must be in range [0.0, 1.0] as it represents a probability.
//
// Parameters:
//   - shrinkage: Shrinkage probability to clamp
//
// Returns:
//   - Shrinkage clamped to [0.0, 1.0]
func ClampShrinkage(shrinkage float64) float64 {
	return ClampFloat64(shrinkage, 0.0, 1.0)
}

// ClampConfidence is a specialized clamp for confidence values.
// Confidence must be in range [0.0, 1.0].
//
// Parameters:
//   - confidence: Confidence value to clamp
//
// Returns:
//   - Confidence clamped to [0.0, 1.0]
func ClampConfidence(confidence float64) float64 {
	return ClampFloat64(confidence, 0.0, 1.0)
}

// SqrtFloat64 returns the square root of a non-negative float64 value.
// Returns 0 for negative inputs (defensive; should not occur in practice).
// This helper is exported for sub-package use where importing math directly
// is undesirable to keep source files import-free.
func SqrtFloat64(v float64) float64 {
	if v < 0 {
		return 0
	}
	return math.Sqrt(v)
}

// FoldedCount returns the absolute-value folded histogram count for distance d.
// For d == 0, it returns counts[0] (the zero-coefficient count).
// For d > 0, it returns counts[d] + counts[-d], folding positive and negative
// coefficients at the same distance from zero.
//
// This implements the h(d) notation from Fridrich et al. Equation 3, where
// h(d) represents the count of coefficients with |value| = d.
//
// Go map zero-value semantics ensure that missing keys return 0, so this
// function is safe to call even when one side of the fold has no entries.
//
// Parameters:
//   - hist: DCT coefficient histogram
//   - d: Absolute coefficient distance (must be >= 0)
//
// Returns:
//   - The folded count: counts[0] for d=0, counts[d]+counts[-d] for d>0
func FoldedCount(hist DCTHistogram, d int) int {
	if d == 0 {
		return hist.Counts[0]
	}
	return hist.Counts[d] + hist.Counts[-d]
}

// =============================================================================
// Custom JSON Marshaling for Float Fields
// =============================================================================
//
// Go's encoding/json encodes float64(0) as the bare token "0" (no decimal point).
// Dart's json.decode() parses "0" as int, not double — any downstream cast to
// double will throw a TypeError at runtime. The MarshalJSON methods below use
// jsonFloat64 to force a decimal point on every float64 field (e.g. "0.0").
//
// Only the public result types returned by Analyze() need this treatment;
// internal types are not marshaled through the FFI boundary.
// =============================================================================

// MarshalJSON emits AnalysisResult as JSON with all float64 fields serialized
// as floating-point numbers (e.g. "0.0" rather than "0"). The value receiver is
// required to satisfy json.Marshaler for both AnalysisResult and
// *AnalysisResult values; a pointer receiver would skip the custom marshaling
// when a value (not a pointer) is encoded.
//
//nolint:gocritic // value receiver required so json.Marshaler covers values too.
func (r AnalysisResult) MarshalJSON() ([]byte, error) {
	// Convert per_mode_betas map values to jsonFloat64.
	var pmb map[string]jsonFloat64
	if r.PerModeBetas != nil {
		pmb = make(map[string]jsonFloat64, len(r.PerModeBetas))
		for k, v := range r.PerModeBetas {
			pmb[k] = jsonFloat64(v)
		}
	}

	type alias struct {
		MessageLength      *MessageLengthEstimate `json:"message_length,omitempty"`
		PerModeBetas       map[string]jsonFloat64 `json:"per_mode_betas,omitempty"`
		Calibration        *CalibrationResult     `json:"calibration,omitempty"`
		QualityReliability QualityReliability     `json:"quality_reliability"`
		Verdict            Verdict                `json:"verdict"`
		InconclusiveReason string                 `json:"inconclusive_reason,omitempty"`
		Warnings           []Warning              `json:"warnings,omitempty"`
		Beta               jsonFloat64            `json:"beta"`
		RawBeta            jsonFloat64            `json:"raw_beta"`
		Confidence         jsonFloat64            `json:"confidence"`
		Quality            int                    `json:"quality"`
		Saturated          bool                   `json:"saturated"`
		IsClean            bool                   `json:"is_clean"`
		Inconclusive       bool                   `json:"inconclusive"`
	}
	return json.Marshal(alias{
		MessageLength:      r.MessageLength,
		PerModeBetas:       pmb,
		Calibration:        r.Calibration,
		QualityReliability: r.QualityReliability,
		Warnings:           r.Warnings,
		Beta:               jsonFloat64(r.Beta),
		RawBeta:            jsonFloat64(r.RawBeta),
		Saturated:          r.Saturated,
		Quality:            r.Quality,
		Confidence:         jsonFloat64(r.Confidence),
		IsClean:            r.IsClean,
		Verdict:            r.Verdict,
		Inconclusive:       r.Inconclusive,
		InconclusiveReason: r.InconclusiveReason,
	})
}

// MarshalJSON emits BetaEstimationResult as JSON with all float64 fields
// serialized as floating-point numbers (e.g. "0.0" rather than "0").
func (r BetaEstimationResult) MarshalJSON() ([]byte, error) {
	var pmb map[string]jsonFloat64
	if r.PerModeBetas != nil {
		pmb = make(map[string]jsonFloat64, len(r.PerModeBetas))
		for k, v := range r.PerModeBetas {
			pmb[k] = jsonFloat64(v)
		}
	}
	var pmrb map[string]jsonFloat64
	if r.PerModeRawBetas != nil {
		pmrb = make(map[string]jsonFloat64, len(r.PerModeRawBetas))
		for k, v := range r.PerModeRawBetas {
			pmrb[k] = jsonFloat64(v)
		}
	}

	type alias struct {
		PerModeBetas    map[string]jsonFloat64 `json:"per_mode_betas"`
		PerModeRawBetas map[string]jsonFloat64 `json:"per_mode_raw_betas,omitempty"`
		Beta            jsonFloat64            `json:"beta"`
		Confidence      jsonFloat64            `json:"confidence"`
		MinBeta         jsonFloat64            `json:"min_beta"`
		BetaCV          jsonFloat64            `json:"beta_cv"`
		RawBeta         jsonFloat64            `json:"raw_beta"`
		IsClean         bool                   `json:"is_clean"`
		Saturated       bool                   `json:"saturated"`
	}
	return json.Marshal(alias{
		PerModeBetas:    pmb,
		PerModeRawBetas: pmrb,
		Beta:            jsonFloat64(r.Beta),
		Confidence:      jsonFloat64(r.Confidence),
		MinBeta:         jsonFloat64(r.MinBeta),
		BetaCV:          jsonFloat64(r.BetaCV),
		RawBeta:         jsonFloat64(r.RawBeta),
		IsClean:         r.IsClean,
		Saturated:       r.Saturated,
	})
}

// MarshalJSON emits MessageLengthEstimate as JSON with all float64 fields
// serialized as floating-point numbers (e.g. "0.0" rather than "0"). The value
// receiver is required to satisfy json.Marshaler for both MessageLengthEstimate
// and *MessageLengthEstimate values; a pointer receiver would skip the custom
// marshaling when a value is encoded.
//
//nolint:gocritic // value receiver required so json.Marshaler covers values too.
func (m MessageLengthEstimate) MarshalJSON() ([]byte, error) {
	type alias struct {
		Candidates                []MatrixKCandidate `json:"candidates,omitempty"`
		MessageBits               int                `json:"message_bits"`
		MessageBytes              int                `json:"message_bytes"`
		PayloadBits               int                `json:"payload_bits"`
		PayloadBytes              int                `json:"payload_bytes"`
		UsableCoefficients        int                `json:"usable_coefficients"`
		ModifiedCoefficients      int                `json:"modified_coefficients"`
		MatrixEmbeddingK          int                `json:"matrix_embedding_k"`
		MatrixEmbeddingEfficiency jsonFloat64        `json:"matrix_embedding_efficiency"`
		ShrinkageProbability      jsonFloat64        `json:"shrinkage_probability"`
		ModificationRate          jsonFloat64        `json:"modification_rate"`
		ReliableFloor             jsonFloat64        `json:"reliable_floor"`
		BelowReliableFloor        bool               `json:"below_reliable_floor"`
	}
	return json.Marshal(alias{
		MessageBits:               m.MessageBits,
		MessageBytes:              m.MessageBytes,
		PayloadBits:               m.PayloadBits,
		PayloadBytes:              m.PayloadBytes,
		UsableCoefficients:        m.UsableCoefficients,
		ModifiedCoefficients:      m.ModifiedCoefficients,
		MatrixEmbeddingK:          m.MatrixEmbeddingK,
		MatrixEmbeddingEfficiency: jsonFloat64(m.MatrixEmbeddingEfficiency),
		ShrinkageProbability:      jsonFloat64(m.ShrinkageProbability),
		ModificationRate:          jsonFloat64(m.ModificationRate),
		ReliableFloor:             jsonFloat64(m.ReliableFloor),
		BelowReliableFloor:        m.BelowReliableFloor,
		Candidates:                m.Candidates,
	})
}

// MarshalJSON emits CalibrationResult as JSON with all float64 fields
// serialized as floating-point numbers (e.g. "0.0" rather than "0").
func (c CalibrationResult) MarshalJSON() ([]byte, error) {
	var qd map[int]jsonFloat64
	if c.QualityDistances != nil {
		qd = make(map[int]jsonFloat64, len(c.QualityDistances))
		for k, v := range c.QualityDistances {
			qd[k] = jsonFloat64(v)
		}
	}

	type alias struct {
		QualityDistances   map[int]jsonFloat64 `json:"quality_distances"`
		BestQuality        int                 `json:"best_quality"`
		CalibratedBeta     jsonFloat64         `json:"calibrated_beta"`
		UncalibratedBeta   jsonFloat64         `json:"uncalibrated_beta"`
		Confidence         jsonFloat64         `json:"confidence"`
		IsDoubleCompressed bool                `json:"is_double_compressed"`
	}
	return json.Marshal(alias{
		QualityDistances:   qd,
		BestQuality:        c.BestQuality,
		CalibratedBeta:     jsonFloat64(c.CalibratedBeta),
		UncalibratedBeta:   jsonFloat64(c.UncalibratedBeta),
		Confidence:         jsonFloat64(c.Confidence),
		IsDoubleCompressed: c.IsDoubleCompressed,
	})
}
