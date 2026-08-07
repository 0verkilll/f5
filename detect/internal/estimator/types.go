// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator

// =============================================================================
// Estimator-Local Types
// =============================================================================
//
// These types mirror the root steganalysis package types. The root package
// converts between these types and steganalysis types when wiring the facade.
// This avoids circular imports between root and estimator.
// =============================================================================

// DCTHistogram represents a histogram of DCT coefficient values for a specific
// frequency band and color component. This is a local copy of the root type
// to avoid circular imports between the root and estimator packages.
type DCTHistogram struct {
	Counts        map[int]int
	Component     int
	FrequencyBand int
}

// DCTCoefficient represents a single DCT coefficient with its position
// information in the 8x8 DCT block. This is a local copy of the root type
// to avoid circular imports between the root and estimator packages.
type DCTCoefficient struct {
	Row       int
	Col       int
	Component int
	Value     int16
}

// BetaEstimationResult contains the results of beta (modification rate)
// estimation, including per-mode breakdown and variance statistics. This is a
// local copy of the root type to avoid circular imports between the root and
// estimator packages.
type BetaEstimationResult struct {
	PerModeBetas map[string]float64
	// PerModeRawBetas mirrors PerModeBetas but holds the unclamped per-mode
	// values. Useful for diagnosing which DCT mode is driving saturation.
	PerModeRawBetas map[string]float64
	// Beta is the average across valid per-mode estimates clamped to [0, 1].
	// This is the value used by IsClean / detection-threshold logic and the
	// message-length formula. Backwards-compatible field.
	Beta float64
	// RawBeta is the unclamped average across per-mode estimates BEFORE the
	// [0,1] clamp. Values outside [0, 1] indicate the cover-image histogram
	// estimate has diverged from reality — typically caused by small images,
	// very high quality factors (Q > 91), or double JPEG compression. When
	// RawBeta differs substantially from Beta, the message-size estimate is
	// unreliable; treat Saturated as a "low confidence" signal regardless of
	// what the Beta or Confidence fields say.
	RawBeta    float64
	Confidence float64
	MinBeta    float64
	BetaCV     float64
	// Saturated reports whether the raw estimator output was outside [0,1]
	// before clamping. True is a strong signal that the cover-image
	// histogram reconstruction failed and downstream estimates derived from
	// Beta should be treated as unreliable.
	Saturated bool
	IsClean   bool
}

// MessageLengthEstimate contains the estimated hidden message size derived from
// the modification rate, matrix embedding efficiency, and shrinkage probability.
// This is a local copy of the root type to avoid circular imports between the
// root and estimator packages.
//
// # MessageBits/Bytes vs PayloadBits/Bytes
//
// MessageBits/Bytes is M from Fridrich §3.3 — the estimated number of matrix-
// encoded bits. The F5 32-bit header (Westfeld 2001 §3) is embedded as raw LSB
// bits BEFORE matrix encoding and is NOT included in M. However, because the β
// estimator cannot distinguish header modifications from payload modifications,
// M̂ is slightly inflated by the header's contribution. PayloadBits/Bytes applies
// a conservative correction (subtracts HeaderBits) to give an approximate
// user-visible plaintext length. When comparing against a known input file size,
// use PayloadBytes; when comparing against the paper's M formula directly, use
// MessageBytes.
type MessageLengthEstimate struct {
	// Candidates holds per-k message-size estimates produced when the
	// caller didn't pin a specific k. Each entry mirrors the headline
	// fields above for one candidate k value, plus a self-consistency
	// flag indicating whether F5's own optimal-k selection algorithm
	// would pick that k for the predicted message size. The slice is
	// nil when the caller forced a specific k via WithMatrixK.
	Candidates                []MatrixKCandidate
	MessageBits               int
	MessageBytes              int
	PayloadBits               int
	PayloadBytes              int
	UsableCoefficients        int
	ModifiedCoefficients      int
	MatrixEmbeddingK          int
	MatrixEmbeddingEfficiency float64
	ShrinkageProbability      float64
	ModificationRate          float64
}

// MatrixKCandidate is a per-k message-size hypothesis. The estimator emits
// one candidate per k in [1, 8] when running in auto-k mode, ranking them by
// SelfConsistent (Fridrich §3.3: F5's own optimal-k formula picks this k for
// the implied message size, so the embed-side and the analysis side agree).
//
// Fields:
//   - K: matrix encoding parameter under test
//   - MessageBits/Bytes: predicted total matrix-encoded size at this k
//     (matches Fridrich's M — includes the 32-bit F5 header)
//   - PayloadBits/Bytes: user-visible plaintext size (MessageBits − 32)
//   - ModifiedCoefficients: predicted total coefficient modifications
//   - SelfConsistent: F5.SelectOptimalK(usable, MessageBits) returns this K
//   - FitsCapacity: cover image actually has enough usable coefficients
//     for the predicted message at this k
type MatrixKCandidate struct {
	K                    int
	MessageBits          int
	MessageBytes         int
	PayloadBits          int
	PayloadBytes         int
	ModifiedCoefficients int
	SelfConsistent       bool
	FitsCapacity         bool
}

// =============================================================================
// Algorithm Constants
// =============================================================================

const (
	// DefaultBetaThreshold is the default threshold for classifying images as clean.
	DefaultBetaThreshold = 0.125

	// DefaultCropPixels is the number of pixels to crop from each edge.
	DefaultCropPixels = 4

	// DefaultBlurEpsilon is the blur strength for the 3x3 low-pass filter.
	DefaultBlurEpsilon = 0.01

	// CoeffRangeMin is the minimum DCT coefficient value analyzed in histograms.
	CoeffRangeMin = -5

	// CoeffRangeMax is the maximum DCT coefficient value analyzed in histograms.
	CoeffRangeMax = 5

	// NumLowFrequencyModes is the number of DCT frequency modes used in analysis.
	NumLowFrequencyModes = 3

	// FrequencyBandMode12 is the frequency band index for the Fridrich paper's
	// mode (1,2): the first horizontal AC coefficient. Paper uses 1-indexed
	// (k,l) where (1,1)=DC, so (1,2) is the 0-indexed array position (0,1).
	// FrequencyBand = row*8 + col = 0*8 + 1 = 1.
	FrequencyBandMode12 = 1

	// FrequencyBandMode21 is the frequency band index for the Fridrich paper's
	// mode (2,1): the first vertical AC coefficient. 0-indexed position (1,0).
	// FrequencyBand = 1*8 + 0 = 8.
	FrequencyBandMode21 = 8

	// FrequencyBandMode22 is the frequency band index for the Fridrich paper's
	// mode (2,2): the first diagonal AC coefficient. 0-indexed position (1,1).
	// FrequencyBand = 1*8 + 1 = 9.
	FrequencyBandMode22 = 9
)

// =============================================================================
// Shared Helpers
// =============================================================================

// FoldedCount returns the absolute-value folded histogram count for distance d.
// For d == 0, it returns counts[0] (the zero-coefficient count).
// For d > 0, it returns counts[d] + counts[-d], folding positive and negative
// coefficients at the same distance from zero.
func FoldedCount(hist DCTHistogram, d int) int {
	if d == 0 {
		return hist.Counts[0]
	}
	return hist.Counts[d] + hist.Counts[-d]
}

// =============================================================================
// Error Types
// =============================================================================

// Error represents an error from the estimator package.
type Error struct {
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Message
}

const (
	// ErrCodeEmptyHistograms is the error code returned when histogram input
	// contains no data, typically because the image has no DCT coefficients
	// in the analyzed range or coefficient extraction failed.
	ErrCodeEmptyHistograms = "empty_histograms"

	// ErrCodeMatrixKOutOfRange is the error code returned when the matrix
	// embedding parameter k is outside the valid range of 1 to 9, as defined
	// by the F5 specification.
	ErrCodeMatrixKOutOfRange = "matrix_k_out_of_range"
)

// ErrEmptyHistograms returns an error for empty histogram input.
func ErrEmptyHistograms() *Error {
	return &Error{
		Code:    ErrCodeEmptyHistograms,
		Message: translate("error.empty_histograms", "histogram contains no data"),
	}
}

// ErrMatrixKOutOfRange returns an error for matrix k parameter out of range.
func ErrMatrixKOutOfRange() *Error {
	return &Error{
		Code:    ErrCodeMatrixKOutOfRange,
		Message: translate("error.matrix_k_out_of_range", "matrix k must be between 1 and 9"),
	}
}
