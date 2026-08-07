// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package steganalysis provides statistical detection of F5 steganography in JPEG images.
//
// This package implements the Fridrich et al. "Breaking F5" attack, a statistical method
// for detecting hidden messages in JPEG images encoded using the F5 steganographic algorithm.
// The attack estimates the modification rate (beta) by analyzing DCT coefficient histograms
// and comparing them to estimated cover-image histograms.
//
// This file contains:
//   - Core interfaces following SOLID principles (ISP, DIP, SRP)
//   - Package logger and configuration
//   - Functional options for Analyze()
//   - Public API functions (Analyze, DetectF5)
//   - Internal analyzer pipeline
//   - Quality reliability assessment
//   - JPEG validation (validateInput, hasEOIMarker, markers, MinImageSize)
//   - Codec adapter wrappers (JPEGCodec, CoefficientExtractor, ImageProcessor)
//   - Estimator adapter wrappers (BetaEstimator, HistogramEstimator, MessageLengthEstimator)
//   - Calibration adapter wrappers (HistogramCalibrator)
//   - Validation helpers (safeMul, dimension checks, epsilon/quality/crop validation)
//   - Factory functions for creating wrapped sub-package instances
//
// Reference: J. Fridrich, M. Goljan, D. Hogea, "Steganalysis of JPEG Images:
// Breaking the F5 Algorithm," Information Hiding 2002, LNCS 2578, pp. 310-323,
// Springer-Verlag, 2002.
package detect

import (
	"errors"
	"math"
	"strconv"
	"sync"

	"github.com/0verkilll/jpeg"
	"github.com/0verkilll/logger"

	"github.com/0verkilll/f5/detect/internal/calibration"
	"github.com/0verkilll/f5/detect/internal/codec"
	"github.com/0verkilll/f5/detect/internal/estimator"
)

// =============================================================================
// Core Steganalysis Interfaces
// =============================================================================

// BetaEstimator estimates the modification rate (beta) in a suspected stego-image.
//
// The modification rate beta represents the fraction of DCT coefficients that have
// been modified by the F5 steganographic algorithm. A clean image has beta near 0,
// while an image with hidden data has beta > 0.
//
// This interface implements the Fridrich et al. least-squares estimation formula
// for calculating beta from stego and estimated cover histograms.
//
// Implementations must be safe for concurrent use.
type BetaEstimator interface {
	// EstimateBeta calculates beta by analyzing multiple DCT frequency modes.
	//
	// The method:
	//  1. Calculates beta for each of the low-frequency modes (1,2), (2,1), (2,2)
	//  2. Filters out negative betas (indicating estimation error for that mode)
	//  3. Averages the valid (positive) betas to get the final estimate
	//
	// Parameters:
	//   - stegoHistograms: DCT coefficient histograms from the suspected stego-image
	//   - coverHistograms: DCT coefficient histograms from the estimated cover-image
	//
	// Returns:
	//   - *BetaEstimationResult: Contains overall beta, per-mode betas, confidence, and clean classification
	//   - error: If histograms are empty or invalid
	//
	// Example:
	//   result, err := estimator.EstimateBeta(stegoHists, coverHists)
	//   if err != nil { return err }
	//   if result.IsClean {
	//       fmt.Println("Image appears clean")
	//   } else {
	//       fmt.Printf("Detected modification rate: %.2f%%\n", result.Beta * 100)
	//   }
	EstimateBeta(stegoHistograms, coverHistograms []DCTHistogram) (*BetaEstimationResult, error)

	// EstimateBetaForMode implements the Fridrich least-squares formula for a single DCT mode.
	//
	// Formula (Equation 3 from paper):
	//   beta = [h(1)*[H(0) - h(0)] + [H(1) - h(1)]*[h(2) - h(1)]] / [h(1)^2 + [h(2) - h(1)]^2]
	//
	// Where:
	//   - H(d) = stego-image histogram at coefficient value d
	//   - h(d) = estimated cover-image histogram at coefficient value d
	//
	// Parameters:
	//   - stegoHist: DCT coefficient histogram from stego-image for this mode
	//   - coverHist: DCT coefficient histogram from estimated cover-image for this mode
	//
	// Returns:
	//   - beta: Estimated modification rate in range [0, 1]
	//   - confidence: Estimation confidence (based on denominator magnitude)
	//   - error: If calculation cannot be performed
	EstimateBetaForMode(stegoHist, coverHist DCTHistogram) (beta, confidence float64, err error)
}

// HistogramEstimator estimates the cover-image DCT histogram from a suspected stego-image.
//
// This interface implements the Fridrich et al. crop-and-recompress method:
//  1. Decode the stego-image to pixel domain
//  2. Crop edges (removes block boundary artifacts)
//  3. Apply slight blur (reduces quantization noise)
//  4. Recompress with the same quality factor
//  5. Extract DCT coefficients from recompressed image
//
// The recompressed image serves as an estimate of what the original cover-image
// histogram would look like.
//
// Implementations must be safe for concurrent use.
type HistogramEstimator interface {
	// EstimateCoverHistogram implements the complete crop-and-recompress pipeline.
	//
	// Parameters:
	//   - stegoImage: Complete JPEG file data of the suspected stego-image
	//
	// Returns:
	//   - stegoHistograms: DCT coefficient histograms from the original stego-image (3 low-frequency modes)
	//   - coverHistograms: DCT coefficient histograms from the recompressed (estimated cover) image (3 low-frequency modes)
	//   - quality: Detected JPEG quality factor of the original image
	//   - coverTotalP: Total non-zero luminance AC coefficients across ALL frequency modes in the estimated cover image.
	//     This is the global P needed for message length estimation per the Fridrich paper.
	//   - coverTotalAbsH1: Total |value|=1 luminance AC coefficients across ALL frequency modes in the estimated cover image.
	//     This is the global h(1) needed for shrinkage probability computation.
	//   - error: If any step of the pipeline fails
	//
	// Example:
	//   stegoHists, coverHists, quality, coverP, coverH1, err := estimator.EstimateCoverHistogram(jpegData)
	//   if err != nil { return err }
	//   fmt.Printf("Detected quality: %d, global P: %d\n", quality, coverP)
	EstimateCoverHistogram(stegoImage []byte) (
		stegoHistograms []DCTHistogram,
		coverHistograms []DCTHistogram,
		quality int,
		coverTotalP int,
		coverTotalAbsH1 int,
		err error,
	)
}

// HistogramCalibrator implements double compression detection and calibration.
//
// JPEG images that have been compressed multiple times exhibit characteristic
// histogram artifacts. This interface detects double compression and adjusts
// the beta estimation accordingly by testing multiple quality factors.
//
// The calibration process:
//  1. For each test quality factor Q_i:
//     a. Estimate cover histogram using Q_i calibration
//     b. Calculate beta_i using least-squares
//     c. Calculate L2 distance between stego and expected histograms
//  2. Select the quality factor that minimizes L2 distance
//  3. Return the calibrated beta for that quality factor
//
// Implementations must be safe for concurrent use.
type HistogramCalibrator interface {
	// CalculateL2Distance computes the L2 distance between observed stego histogram
	// and expected histogram based on cover estimate and modification rate.
	//
	// Formula (Section 4 from paper):
	//   E = sum_j[(H(0) - h(0) - beta*h(1))^2 + (H(j) - (1-beta)*h(j) - beta*h(j+1))^2]
	//
	// Parameters:
	//   - stegoHist: Observed stego-image histogram
	//   - coverHist: Estimated cover-image histogram
	//   - beta: Modification rate to test
	//
	// Returns:
	//   - distance: L2 distance (lower = better fit)
	//   - error: If beta is out of range [0, 1]
	CalculateL2Distance(stegoHist, coverHist DCTHistogram, beta float64) (float64, error)

	// CalibrateWithMultipleQF tests multiple quality factors to find the best beta estimate.
	//
	// This handles double-compressed images where the original quality factor
	// differs from the current quality factor.
	//
	// Parameters:
	//   - stegoImage: Complete JPEG file data
	//   - stegoQuality: Detected quality factor of the stego-image
	//   - stegoHistograms: Pre-computed stego-image histograms
	//   - qualityFactors: List of quality factors to test
	//
	// Returns:
	//   - *CalibrationResult: Contains best quality, calibrated beta, and confidence
	//   - error: If calibration fails
	CalibrateWithMultipleQF(
		stegoImage []byte,
		stegoQuality int,
		stegoHistograms []DCTHistogram,
		qualityFactors []int,
	) (*CalibrationResult, error)
}

// MessageLengthEstimator estimates the hidden message length from beta and histograms.
//
// Once the modification rate (beta) is known, we can estimate how many bits
// of hidden data are embedded in the image. This takes into account:
//   - Matrix embedding efficiency (F5 uses (1, 2^k-1, k) codes)
//   - Shrinkage probability (coefficients that become zero after modification)
//   - Total usable coefficients in the image
//
// The P (total non-zero coefficients) and h(1) (total |value|=1 coefficients) values
// used in the formula are computed from ALL AC frequency modes in the estimated cover
// image, not just the 3 modes used for beta estimation. This matches the Fridrich
// paper's definition.
//
// Implementations must be safe for concurrent use.
type MessageLengthEstimator interface {
	// EstimateMessageLength calculates the estimated hidden message size.
	//
	// The formula: M = W(k) * m, where:
	//   - M = message length in bits
	//   - W(k) = matrix embedding efficiency = k * 2^k / (2^k - 1)
	//   - m = number of modified coefficients = beta * P * (1 - P_S)
	//   - P = total usable (non-zero) AC coefficients from ALL modes in the estimated cover image
	//   - P_S = shrinkage probability = h(1) / P, where h(1) is from ALL AC modes
	//
	// Parameters:
	//   - beta: Estimated modification rate from BetaEstimator
	//   - stegoHistograms: DCT coefficient histograms from stego-image (3 low-frequency modes, for validation)
	//   - coverHistograms: DCT coefficient histograms from estimated cover (3 low-frequency modes, for validation)
	//   - matrixK: Matrix embedding parameter k (1-9 per F5 spec, Westfeld 2001)
	//   - coverTotalP: Total non-zero luminance AC coefficients across ALL frequency modes in the estimated cover image
	//   - coverTotalAbsH1: Total |value|=1 luminance AC coefficients across ALL frequency modes in the estimated cover image
	//
	// Returns:
	//   - *MessageLengthEstimate: Contains message size in bits/bytes and intermediate values
	//   - error: If inputs are invalid
	EstimateMessageLength(
		beta float64,
		stegoHistograms, coverHistograms []DCTHistogram,
		matrixK int,
		coverTotalP int,
		coverTotalAbsH1 int,
	) (*MessageLengthEstimate, error)

	// CalculateMatrixEfficiency returns the matrix embedding efficiency W(k).
	//
	// Formula: W(k) = k * 2^k / (2^k - 1)
	//
	// Values for common k:
	//   - k=1: W(1) = 2.0 (1 change embeds 1 bit)
	//   - k=2: W(2) = 8/3 = 2.67 (1 change embeds ~2.67 bits)
	//   - k=3: W(3) = 24/7 = 3.43 (1 change embeds ~3.43 bits)
	//   - k=4: W(4) = 64/15 = 4.27 (1 change embeds ~4.27 bits)
	//   - k=9: W(9) = 4608/511 = 9.02 (1 change embeds ~9.02 bits)
	//
	// Parameters:
	//   - k: Matrix embedding parameter (must be 1-9, per F5 spec)
	//
	// Returns:
	//   - efficiency: Matrix embedding efficiency
	//   - error: If k is out of valid range
	CalculateMatrixEfficiency(k int) (float64, error)
}

// =============================================================================
// JPEG Integration Interfaces
// =============================================================================
//
// These interfaces define the contract for JPEG processing operations required
// by the steganalysis pipeline. They follow the Dependency Inversion Principle:
// the steganalysis core depends on these abstractions, not concrete implementations.
//
// The concrete implementations live in the codec/ sub-package, which wraps the
// github.com/0verkilll/jpeg package. The root facade creates codec
// instances and adapts them to satisfy these interfaces.
// =============================================================================

// JPEGCodec provides JPEG encoding, decoding, and analysis operations.
//
// This interface abstracts the JPEG codec to enable dependency injection
// and testing with mock implementations. It combines encoding/decoding
// with quality detection to provide a unified JPEG processing interface.
//
// Implementations must be safe for concurrent use.
type JPEGCodec interface {
	// Decode decompresses JPEG data to raw pixel values.
	//
	// The returned pixels are in RGB format, row-major order:
	//   - pixels[y*width*3 + x*3 + 0] = Red
	//   - pixels[y*width*3 + x*3 + 1] = Green
	//   - pixels[y*width*3 + x*3 + 2] = Blue
	//
	// Parameters:
	//   - data: Complete JPEG file data
	//
	// Returns:
	//   - pixels: Raw RGB pixel data
	//   - width: Image width in pixels
	//   - height: Image height in pixels
	//   - error: If decoding fails or data is not valid JPEG
	Decode(data []byte) (pixels []byte, width, height int, err error)

	// Encode compresses raw pixel data to JPEG format.
	//
	// The input pixels must be in RGB format, row-major order.
	//
	// Parameters:
	//   - pixels: Raw RGB pixel data
	//   - width: Image width in pixels
	//   - height: Image height in pixels
	//   - quality: JPEG quality factor (1-100)
	//
	// Returns:
	//   - data: Complete JPEG file data
	//   - error: If encoding fails or dimensions are invalid
	Encode(pixels []byte, width, height, quality int) (data []byte, err error)

	// QualityFactor returns the detected quality factor of the last decoded image.
	//
	// This method must be called after Decode() to get meaningful results.
	// The quality factor is estimated from the quantization tables.
	//
	// Returns:
	//   - quality: Estimated quality factor (1-100), or 0 if not detected
	QualityFactor() int

	// IsBaseline returns whether the last decoded image was baseline JPEG.
	//
	// This method must be called after Decode() to get meaningful results.
	// F5 steganalysis only works on baseline JPEGs (SOF0).
	//
	// Returns:
	//   - baseline: True if baseline JPEG, false otherwise
	IsBaseline() bool
}

// CoefficientExtractor extracts DCT coefficients from JPEG data.
//
// DCT coefficient access is essential for steganalysis but not available
// through standard JPEG libraries. This interface abstracts coefficient
// extraction to support different JPEG parsers.
//
// Implementations must be safe for concurrent use.
type CoefficientExtractor interface {
	// Extract retrieves all DCT coefficients from a JPEG file.
	//
	// The returned coefficients include position information for per-mode analysis.
	// Coefficients are returned for all color components (Y, Cb, Cr).
	//
	// Parameters:
	//   - data: Complete JPEG file data
	//
	// Returns:
	//   - coefficients: Slice of DCT coefficients with position metadata
	//   - error: If extraction fails or data is not valid JPEG
	//
	// Note: This is a computationally expensive operation. For large images,
	// consider caching results if multiple analyzes are needed.
	Extract(data []byte) ([]DCTCoefficient, error)
}

// ImageProcessor provides image manipulation operations.
//
// These operations are used in the crop-and-recompress pipeline to estimate
// the cover-image histogram. The interface abstracts image processing to
// enable different implementations and testing.
//
// Implementations must be safe for concurrent use.
type ImageProcessor interface {
	// ConvertToYCbCr converts RGB pixels to YCbCr color space.
	//
	// Parameters:
	//   - rgbPixels: Raw RGB pixel data (row-major, 3 bytes per pixel)
	//   - width: Image width in pixels
	//   - height: Image height in pixels
	//
	// Returns:
	//   - ycbcrPixels: YCbCr pixel data (row-major, 3 bytes per pixel: Y, Cb, Cr)
	//   - error: If conversion fails
	ConvertToYCbCr(rgbPixels []byte, width, height int) (ycbcrPixels []byte, err error)

	// ConvertToRGB converts YCbCr pixels to RGB color space.
	//
	// Parameters:
	//   - ycbcrPixels: YCbCr pixel data (row-major, 3 bytes per pixel)
	//   - width: Image width in pixels
	//   - height: Image height in pixels
	//
	// Returns:
	//   - rgbPixels: Raw RGB pixel data (row-major, 3 bytes per pixel)
	//   - error: If conversion fails
	ConvertToRGB(ycbcrPixels []byte, width, height int) (rgbPixels []byte, err error)

	// CropImage shifts the image origin by cropSize pixels from the top-left
	// and returns the trimmed pixel buffer (the right and bottom edges are
	// preserved). This implements the Fridrich/Goljan/Hogea (2002) §3.2
	// crop-by-4-pixels step that misaligns the recompression DCT grid with
	// the original 8x8 block structure.
	//
	// Parameters:
	//   - pixels: Raw pixel data (row-major)
	//   - width: Current image width
	//   - height: Current image height
	//   - channels: Number of color channels (typically 3 for RGB or YCbCr)
	//   - cropSize: Number of pixels to shift the origin by (4 for the paper)
	//
	// Returns:
	//   - croppedPixels: Cropped pixel data
	//   - newWidth: Width after cropping (width - cropSize)
	//   - newHeight: Height after cropping (height - cropSize)
	//   - error: If crop size is too large or dimensions are invalid
	CropImage(pixels []byte, width, height, channels, cropSize int) (
		croppedPixels []byte, newWidth, newHeight int, err error,
	)

	// ApplyBlur applies a smoothing blur to reduce quantization noise.
	//
	// Parameters:
	//   - pixels: Raw pixel data (row-major)
	//   - width: Image width
	//   - height: Image height
	//   - channels: Number of color channels
	//   - epsilon: Blur strength parameter (typical value: 0.01)
	//
	// Returns:
	//   - blurredPixels: Blurred pixel data
	//   - error: If dimensions are invalid
	ApplyBlur(pixels []byte, width, height, channels int, epsilon float64) (
		blurredPixels []byte, err error,
	)
}

// Note: ByteBuffer interface has been removed.
// It was previously used by the quality detector for pattern matching.
// Quality detection is now handled by the jpeg package's decoder.QualityFactor().

// =============================================================================
// Package Logger
// =============================================================================

var (
	pkgLogger   logger.Logger = logger.NopLogger{}
	pkgLoggerMu sync.RWMutex
)

// SetLogger sets the logger for the steganalysis package.
// Pass nil to disable logging and reset to the default NopLogger.
// The logger is shared across all goroutines and is thread-safe.
func SetLogger(l logger.Logger) {
	pkgLoggerMu.Lock()
	defer pkgLoggerMu.Unlock()
	if l == nil {
		pkgLogger = logger.NopLogger{}
		return
	}
	pkgLogger = l
}

// GetLogger returns the package logger, or NopLogger if not set.
func GetLogger() logger.Logger {
	pkgLoggerMu.RLock()
	defer pkgLoggerMu.RUnlock()
	return pkgLogger
}

// log returns the package logger for internal use.
func log() logger.Logger {
	return GetLogger()
}

// =============================================================================
// Analyzer Configuration
// =============================================================================

// analyzerConfig holds configuration options for the analysis.
// It is populated via functional options passed to Analyze().
type analyzerConfig struct {
	// logger is the per-call logger. If nil, the package-level logger is used.
	logger logger.Logger

	// backend, if non-nil, replaces the default CPU crop-and-recompress
	// histogram estimator. This is the seam where alternate backends
	// (GPU/nvJPEG, remote service, fixture playback) plug in. The default
	// CPU path runs when this is nil.
	backend HistogramEstimator

	// qualityFactors is the list of quality factors to test during calibration.
	// If nil or empty, only the detected quality factor is used.
	qualityFactors []int

	// threshold is the beta threshold for classifying images as clean.
	// Images with beta < threshold are classified as clean.
	// Default: DefaultBetaThreshold (0.125)
	threshold float64

	// matrixK is the matrix embedding parameter for message length estimation.
	// F5 uses k=1 by default, but can use k=2,3,4 for better efficiency.
	// When autoMatrixK is true this acts as a starting hint; the analyzer
	// derives k via Fridrich §3.3's optimal-k inference (estimator.EstimateOptimalK).
	// Default: 1
	matrixK int

	// coverCrop and coverBlurEpsilon configure the Fridrich §3.2 crop-and-
	// recompress cover-histogram estimator. coverCrop is the number of pixels
	// removed from each edge before recompression; coverBlurEpsilon is the
	// 3×3 lowpass strength applied after the crop.
	//
	// The paper's defaults are crop=4, ε=0.01 (estimator.DefaultCropPixels /
	// DefaultBlurEpsilon) and remain the package default — they maximise the
	// clean-vs-stego DETECTION separation. For MESSAGE-LENGTH / k ESTIMATION,
	// where the accuracy of the β *magnitude* matters more than detection
	// separation, crop=1 measurably reduces the positive β floor and roughly
	// halves the β-magnitude error (median |β̂−β_true| 0.110→0.065 over a
	// Q75/85/95 sweep) at the cost of ~32% of the detection separation. Set
	// WithCoverCrop(1) when you care about a tight message-length/k number on
	// an image you already believe is stego.
	coverCrop        int
	coverBlurEpsilon float64

	// autoMatrixK enables Fridrich/Goljan/Hogea §3.3 + Liu Eq.(8) optimal-k
	// inference: after estimating β, the analyzer iterates over candidate k
	// values and picks the one F5's own SelectOptimalK rule would have used
	// at embed time for the implied message size. The full per-k candidate
	// list is exposed via AnalysisResult.MessageLength.Candidates.
	// Default: true. WithMatrixK(k) sets this to false (pin k literally).
	autoMatrixK bool

	// useSimpleBeta switches the per-mode β computation from Fridrich
	// Eq.(3) (full 2D least-squares projection) to the H(0)-only simple
	// formula  β = (H(0)-h(0))/h(1). The simple formula is the dominant
	// term of Eq.(3) on natural JPEGs (weight w₀ ≈ 0.83+); empirically it
	// is comparable or slightly more accurate while being ~5× cheaper.
	// When enabled, an additional shrinkage correction β·(1-P_S) is
	// applied to bring β into "useful modifications" semantics, matching
	// the downstream message-length formula.
	// Default: false (use Fridrich Eq.(3) for backwards compat)
	useSimpleBeta bool

	// normalizeProgressive controls whether a progressive (SOF2) JPEG is
	// losslessly transcoded to baseline (SOF0) before analysis instead of
	// being rejected with ErrNotBaselineJPEG.
	//
	// Progressive and baseline are two entropy-coding layouts over the SAME
	// quantized DCT coefficients; the conversion is bit-exact in the
	// coefficient domain (the jpegtran "-optimize" reversal). Because the
	// Fridrich attack only reads those coefficients and the decoded pixels —
	// both preserved by the transcode — normalizing a progressive carrier
	// yields the identical β it would have produced on the baseline original.
	// This matters in practice: social platforms (e.g. X/Twitter) repackage
	// uploaded baseline JPEGs into progressive form losslessly, so an F5
	// payload survives and must still be detectable.
	//
	// Default: true. WithProgressiveSupport(false) restores the historical
	// strict baseline-only behavior.
	normalizeProgressive bool
}

// newDefaultConfig creates an analyzerConfig with default values.
//
// autoMatrixK defaults to TRUE: the Fridrich §3.3 / Liu Eq.(8) optimal-k
// inference runs by default. Without it, the headline message length is
// systematically biased by W(k_true)/W(1) — up to 4× — for the common case
// where F5's embed-side picked k>1. WithMatrixK(k) opts back in to a fixed
// k by setting autoMatrixK to false.
func newDefaultConfig() *analyzerConfig {
	return &analyzerConfig{
		threshold:            DefaultBetaThreshold,
		matrixK:              1,
		autoMatrixK:          true,
		qualityFactors:       nil,
		logger:               nil,
		normalizeProgressive: true,
		coverCrop:            estimator.DefaultCropPixels,
		coverBlurEpsilon:     estimator.DefaultBlurEpsilon,
	}
}

// getLogger returns the config's logger or falls back to the package logger.
func (c *analyzerConfig) getLogger() logger.Logger {
	if c.logger != nil {
		return c.logger
	}
	return log()
}

// =============================================================================
// Functional Options
// =============================================================================

// Option is a function that configures the analyzer.
// Options are passed to Analyze() to customize behavior.
type Option func(*analyzerConfig)

// WithThreshold sets a custom beta threshold for clean/stego classification.
func WithThreshold(threshold float64) Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil {
			return
		}
		cfg.threshold = threshold
	}
}

// WithMatrixK sets the matrix embedding parameter for message length estimation
// and disables auto-k inference. Use this when you know the exact k F5 used.
//
// Auto-k inference (Fridrich §3.3 + Liu Eq.(8)) is on by default; calling
// WithMatrixK pins k to the supplied value and turns auto-k off. If you want
// the literal k to act as a hint while still running auto-k, set both
// WithMatrixK and WithAutoMatrixK in that order — WithAutoMatrixK flips
// auto-k back on.
func WithMatrixK(k int) Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil {
			return
		}
		cfg.matrixK = k
		cfg.autoMatrixK = false
	}
}

// WithCoverCrop sets the edge crop (in pixels) used by the Fridrich §3.2
// cover-histogram estimator. The package default is estimator.DefaultCropPixels
// (4), which the paper specifies and which maximises clean-vs-stego DETECTION
// separation.
//
// Pass WithCoverCrop(1) when you want the most accurate β MAGNITUDE — and
// hence the tightest message-length / matrix-k estimate — on an image you
// already believe carries an F5 payload. Crop=1 measurably lowers the positive
// β floor and roughly halves the β-magnitude error (median |β̂−β_true|
// 0.110→0.065 across a Q75/85/95 sweep), trading ~32% of the detection
// separation. crop=0 disables the edge crop entirely (preserves block
// alignment); values >4 are accepted but rarely help.
func WithCoverCrop(pixels int) Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil || pixels < 0 {
			return
		}
		cfg.coverCrop = pixels
	}
}

// WithCoverBlurEpsilon sets the 3×3 lowpass strength applied to the cropped
// cover estimate before recompression (paper §3.2's B matrix, B22=1−4ε). The
// package default is estimator.DefaultBlurEpsilon (0.01). ε=0 skips blurring.
func WithCoverBlurEpsilon(epsilon float64) Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil || epsilon < 0 {
			return
		}
		cfg.coverBlurEpsilon = epsilon
	}
}

// WithSimpleBeta switches the per-mode β estimation from Fridrich Eq.(3)
// (full 2D least-squares projection) to the H(0)-only simple formula
// β = (H(0)-h(0))/h(1) with optional shrinkage correction.
//
// # When to use
//
// Always, on natural-photo JPEGs. The simple formula is the dominant term
// of Eq.(3) in this regime (weight w₀ ≈ 0.83 on a Q=85 photographic image,
// > 0.99 on more deeply-quantized images), so dropping the y₁/v₁
// correction loses very little. In our experiments it's actually a tad
// MORE accurate than Eq.(3) — the v₁ term tends to amplify cover-histogram-
// estimate noise more than it suppresses it.
//
// # When NOT to use
//
// On synthetic / textureless / non-photographic covers where h(1) and
// h(2) might be of comparable magnitude, the v₁ correction in Eq.(3)
// matters more. Stick with the default in that case (or run both and
// compare via AnalysisResult.PerModeBetas).
//
// # Speed
//
// The β formula is not the steganalysis hot path — the cover-histogram
// reconstruction (crop + lowpass + recompress) dominates by ~99%. So this
// option is more about REASONING about β (the simple formula is much
// easier to inspect) than about wall-clock speed. Where it does pay off
// is in batch screening of many images where you care about the per-mode
// β rather than the headline single number.
func WithSimpleBeta() Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil {
			return
		}
		cfg.useSimpleBeta = true
	}
}

// WithAutoMatrixK enables F5 optimal-k inference per Fridrich/Goljan/Hogea
// (2002) §3.3 and Liu et al. (2020) Eq.(8). The analyzer iterates k = 1..8,
// computes the implied message size at each k from the estimated β, and
// selects the k that F5's own SelectOptimalK algorithm would have chosen at
// embed time for that message size. The per-k candidate list is exposed via
// AnalysisResult.MessageLength.Candidates so callers can see all hypotheses,
// not just the headline pick.
//
// Auto-k is ON by default. This option exists to re-enable it after a
// WithMatrixK call (WithMatrixK pins k literally and turns auto-k off);
// calling it on a fresh analyzer is a no-op.
//
// When β has saturated (BetaEstimationResult.Saturated == true) the message
// length is not reported at all (the formula diverges), but the candidate
// list is still surfaced via AnalysisResult.MessageLength.Candidates for
// manual inspection.
func WithAutoMatrixK() Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil {
			return
		}
		cfg.autoMatrixK = true
	}
}

// WithQualityFactors enables the Fridrich §4 multi-quality double-compression
// calibrator and supplies the candidate PRIMARY quality factors to sweep.
//
// When the cover was already a JPEG before F5 recompressed it (the common case
// for images pulled off the web), the single-compression β estimate is
// catastrophically biased — it typically saturates toward 1. The calibrator
// inserts a "compress at candidate-primary-Q / decompress" step before the
// table-matched recompress, computes the L2 fit of Fridrich Eq.(1) against the
// observed stego histogram for each candidate, and adopts the β from the
// best-fitting primary Q. On Q75→Q92 double-compressed stego this cuts the
// median β error from ~0.94 to ~0.08 (measured); the result's Calibration field
// carries the per-Q L2 distances, the recovered BestQuality, and the
// IsDoubleCompressed flag, and a WarningDoubleCompression is emitted when it
// fires.
//
// Pass a sweep that brackets the plausible primary qualities, e.g.
// []int{60,65,70,75,80,85,90}. The cost is one extra crop/recompress per
// candidate, so keep the list focused. Nil/empty keeps the fast
// single-compression path (no calibration).
func WithQualityFactors(qualityFactors []int) Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil {
			return
		}
		cfg.qualityFactors = qualityFactors
	}
}

// WithLogger sets a per-call logger for this analysis.
func WithLogger(l logger.Logger) Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil {
			return
		}
		cfg.logger = l
	}
}

// =============================================================================
// Public API Functions
// =============================================================================

// Analyze performs complete F5 steganalysis on JPEG image data.
func Analyze(imageData []byte, opts ...Option) (result *AnalysisResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			log().Debug("panic recovered in Analyze", "panic_value", "recovered")
			result = nil
			err = ErrPanicInAnalyze()
		}
	}()

	cfg := newDefaultConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}

	callLogger := cfg.getLogger()
	callLogger.Debug("starting F5 steganalysis", "image_size", len(imageData))

	// Capture the original bytes for structural signature analysis before the
	// progressive->baseline normalization below rewrites them, so the format
	// signature reflects the file as it actually arrived.
	originalData := imageData

	// A progressive carrier holds the identical DCT coefficients as its
	// baseline original; losslessly normalize it to baseline up front so the
	// rest of the pipeline (and validateInput's baseline gate) sees the form
	// the Fridrich attack expects. No-op for baseline input.
	imageData, normErr := normalizeToBaseline(imageData, cfg, callLogger)
	if normErr != nil {
		return nil, normErr
	}

	if validErr := validateInput(imageData); validErr != nil {
		return nil, validErr
	}

	if cfg.matrixK < 1 || cfg.matrixK > 9 {
		return nil, ErrMatrixKOutOfRange()
	}

	analyzer := newAnalyzer(cfg)

	analysisResult, err := analyzer.analyze(imageData)
	if err != nil {
		return nil, err
	}

	if err := validateBetaResult(analysisResult.Beta, analysisResult.Confidence); err != nil {
		return nil, err
	}
	if err := validateMessageLengthEstimate(analysisResult.MessageLength); err != nil {
		return nil, err
	}

	// Attach structural detection signatures (best-effort: a signature failure
	// must never fail the statistical analysis). The signatures read the ORIGINAL
	// bytes (encoder fingerprint), but the coefficient-capacity count can reuse
	// the baseline we already normalized to above, avoiding a second transcode of
	// a progressive carrier.
	if sigReport, sigErr := signaturesWithBaseline(originalData, imageData); sigErr == nil {
		analysisResult.Signatures = sigReport
	}

	return analysisResult, nil
}

// DetectF5 performs simplified F5 detection, returning only detection status.
//
// COURT-SAFE SEMANTICS: detected is true ONLY when the full analysis returns
// VerdictStego — i.e. β crossed the threshold AND the cover-histogram
// reconstruction was reliable. An inconclusive result (the reconstruction
// diverged, or the quality factor is outside the method's reliable range) is
// reported as detected=false, NOT as a detection. This is the fix for the
// dominant false-positive source: previously any saturated/divergent clean
// image (most re-saved web images) returned detected=true.
//
// Because the boolean cannot distinguish "clean" from "inconclusive", callers
// who must tell those apart — or who need the reason an image was inconclusive —
// should use Detect (which returns the tri-state Verdict and warnings) or the
// full Analyze.
func DetectF5(imageData []byte) (detected bool, confidence float64, err error) { //nolint:revive // DetectF5 is a stable public API name required by the module contract
	defer func() {
		if r := recover(); r != nil {
			log().Debug("panic recovered in DetectF5", "panic_value", "recovered")
			detected = false
			confidence = 0
			err = ErrPanicInDetectF5()
		}
	}()

	result, err := Analyze(imageData)
	if err != nil {
		return false, 0, err
	}

	if !isValidFloat64(result.Confidence) {
		return false, 0, ErrInvalidConfidence()
	}

	return result.Verdict == VerdictStego, result.Confidence, nil
}

// Detection is the tri-state result of Detect: it carries the court-defensible
// Verdict plus the reliability context a caller needs to act on it. Unlike the
// boolean returned by DetectF5, it distinguishes "clean" from "inconclusive"
// and explains why an image could not be decided.
type Detection struct {
	// Verdict is the tri-state classification (clean / stego_detected /
	// inconclusive). Assert a hidden payload ONLY on VerdictStego.
	Verdict Verdict `json:"verdict"`

	// InconclusiveReason explains why Verdict is inconclusive; empty otherwise.
	InconclusiveReason string `json:"inconclusive_reason,omitempty"`

	// Warnings carries every non-fatal issue surfaced during analysis (quality,
	// saturation, variance, inconclusive cause). This is the "surface warnings"
	// path the bare DetectF5 boolean cannot provide.
	Warnings []Warning `json:"warnings,omitempty"`

	// Beta is the (clamped) modification-rate estimate. Meaningful only when
	// Verdict == VerdictStego; for inconclusive results it is unreliable.
	Beta float64 `json:"beta"`

	// Confidence is the overall reliability of the estimate in [0,1].
	Confidence float64 `json:"confidence"`
}

// Detect runs the full analysis and returns the tri-state Detection: the
// court-defensible Verdict, the β estimate, confidence, and the complete
// warnings list. Use this instead of DetectF5 when you need to tell "clean"
// from "inconclusive" or need the warnings that explain a verdict.
func Detect(imageData []byte) (detection *Detection, err error) {
	defer func() {
		if r := recover(); r != nil {
			log().Debug("panic recovered in Detect", "panic_value", "recovered")
			detection = nil
			err = ErrPanicInDetectF5()
		}
	}()

	result, err := Analyze(imageData)
	if err != nil {
		return nil, err
	}
	if !isValidFloat64(result.Confidence) {
		return nil, ErrInvalidConfidence()
	}

	return &Detection{
		Verdict:            result.Verdict,
		Beta:               result.Beta,
		Confidence:         result.Confidence,
		InconclusiveReason: result.InconclusiveReason,
		Warnings:           result.Warnings,
	}, nil
}

// =============================================================================
// Internal Analyzer
// =============================================================================

// analyzer coordinates the steganalysis pipeline components.
type analyzer struct {
	config         *analyzerConfig
	histogramEst   HistogramEstimator
	betaEst        BetaEstimator
	msgEst         MessageLengthEstimator
	coeffExtractor CoefficientExtractor
	jpegCodec      JPEGCodec
	imageProcessor ImageProcessor
	// calibrator runs the Fridrich §4 multi-quality double-compression
	// calibration. Non-nil only when WithQualityFactors supplied candidate
	// primary quality factors; nil keeps the single-compression fast path.
	calibrator HistogramCalibrator
}

// newAnalyzer creates a new analyzer with all required components.
func newAnalyzer(cfg *analyzerConfig) *analyzer {
	// Create JPEG processing components via codec sub-package wrappers
	jpegCodec := NewJPEGCodec()
	imageProcessor := NewImageProcessor()
	coeffExtractor := NewCoefficientExtractor()

	// Create estimators via estimator sub-package, wrapped to root types
	betaEst := &betaEstimatorWrapper{inner: estimator.NewBetaEstimatorWithThreshold(cfg.threshold)}
	var histogramEst HistogramEstimator
	if cfg.backend != nil {
		histogramEst = cfg.backend
	} else {
		histogramEst = &histogramEstimatorWrapper{
			inner: estimator.NewHistogramEstimatorWithCrop(
				jpegCodec,
				imageProcessor,
				&estimatorCoeffExtractorAdapter{inner: coeffExtractor},
				cfg.coverCrop,
				cfg.coverBlurEpsilon,
			),
		}
	}
	msgEst := &messageLengthEstimatorWrapper{inner: estimator.NewMessageLengthEstimator()}

	// Build the §4 double-compression calibrator only when the caller opted in
	// with WithQualityFactors. It reuses the analyzer's own (table-aware) codec
	// and histogram estimator so the uncalibrated β and the calibrated sweep
	// share the same crop/recompress pipeline.
	var calibrator HistogramCalibrator
	if len(cfg.qualityFactors) > 0 {
		inner := calibration.NewHistogramCalibrator(
			&calibrationHistogramEstimatorAdapter{inner: histogramEst},
			&calibrationBetaEstimatorAdapter{inner: betaEst},
			&calibrationJPEGCodecAdapter{inner: jpegCodec},
			&calibrationImageProcessorAdapter{inner: imageProcessor},
			&calibrationCoeffExtractorAdapter{inner: coeffExtractor},
		)
		calibrator = &histogramCalibratorWrapper{inner: inner}
	}

	return &analyzer{
		config:         cfg,
		histogramEst:   histogramEst,
		betaEst:        betaEst,
		msgEst:         msgEst,
		coeffExtractor: coeffExtractor,
		jpegCodec:      jpegCodec,
		imageProcessor: imageProcessor,
		calibrator:     calibrator,
	}
}

// analyze performs the complete steganalysis pipeline.
func (a *analyzer) analyze(imageData []byte) (*AnalysisResult, error) {
	callLogger := a.config.getLogger()

	callLogger.Debug("estimating cover histogram")
	stegoHists, coverHists, quality, coverTotalP, coverTotalAbsH1, err := a.histogramEst.EstimateCoverHistogram(imageData)
	if err != nil {
		return nil, ErrEstimateCoverHistogram(err)
	}
	callLogger.Debug("histogram estimation complete", "quality", quality, "stego_hists", len(stegoHists), "cover_hists", len(coverHists))

	reliability := assessQualityReliability(quality)
	warnings := generateQualityWarnings(quality, reliability)
	callLogger.Debug("quality assessment", "quality", quality, "reliability", string(reliability), "warnings", len(warnings))

	betaResult, err := a.calculateBeta(callLogger, stegoHists, coverHists)
	if err != nil {
		return nil, err
	}

	normalizedConfidence := normalizeConfidence(betaResult.Confidence)
	adjustedConfidence := normalizedConfidence * qualityConfidenceMultiplier(quality)

	result := &AnalysisResult{
		Beta:               betaResult.Beta,
		RawBeta:            betaResult.RawBeta,
		Saturated:          betaResult.Saturated,
		IsClean:            betaResult.IsClean,
		Quality:            quality,
		Confidence:         adjustedConfidence,
		PerModeBetas:       betaResult.PerModeBetas,
		QualityReliability: reliability,
		Warnings:           warnings,
	}

	// Fridrich §4 multi-quality double-compression calibration (opt-in via
	// WithQualityFactors). When the cover was itself JPEG before F5 recompressed
	// it, the single-compression β is biased; the calibrator sweeps candidate
	// PRIMARY qualities, picks the one whose Eq.(1) forward model best fits the
	// observed stego histogram, and reports the calibrated β. We adopt the
	// calibrated estimate as the headline only when double compression is
	// actually detected, so the common single-compression case is untouched.
	if a.calibrator != nil {
		calRes, calErr := a.calibrator.CalibrateWithMultipleQF(
			imageData, quality, stegoHists, a.config.qualityFactors,
		)
		if calErr != nil {
			callLogger.Debug("multi-QF calibration failed", "error", calErr.Error())
		} else if calRes != nil {
			result.Calibration = calRes
			callLogger.Debug("multi-QF calibration complete",
				"best_quality", calRes.BestQuality,
				"calibrated_beta", calRes.CalibratedBeta,
				"uncalibrated_beta", calRes.UncalibratedBeta,
				"double_compressed", calRes.IsDoubleCompressed)
			if calRes.IsDoubleCompressed {
				calibrated := ClampBeta(calRes.CalibratedBeta)
				// A calibrated β pinned at the HIGH clamp boundary (β≥1) is a
				// clamped-from-saturated value, not a recovered estimate: the
				// calibration found a different primary quality but still could
				// not stabilize the cover histogram (it over-counts |1|
				// coefficients and β blows up). Treat only that high-side
				// saturation as inconclusive — a real F5 β never approaches 1.0
				// (full capacity is ≈0.5). The LOW end (β≈0) is the clean case
				// and must NOT be flagged, or clean double-compressed images
				// false-positive. This is what gates the lowered
				// DoubleCompressionThreshold.
				calibSaturated := calRes.CalibratedBeta > 1 || calibrated >= 1.0
				betaResult.Beta = calibrated
				betaResult.RawBeta = calRes.CalibratedBeta
				betaResult.Saturated = calibSaturated
				betaResult.IsClean = !calibSaturated && calibrated < a.config.threshold
				result.Beta = betaResult.Beta
				result.RawBeta = betaResult.RawBeta
				result.IsClean = betaResult.IsClean
				result.Saturated = betaResult.Saturated
				if calibSaturated {
					result.Warnings = append(result.Warnings, Warning{
						Code: WarningDoubleCompression,
						Message: translateWithArgs("warning.double_compression_unresolved",
							"double JPEG compression detected (best primary Q=%d vs stego Q=%d), but calibration could not recover a reliable β (estimate saturated) — result is inconclusive",
							calRes.BestQuality, quality),
					})
				} else {
					result.Warnings = append(result.Warnings, Warning{
						Code: WarningDoubleCompression,
						Message: translateWithArgs("warning.double_compression",
							"double JPEG compression detected (best primary Q=%d vs stego Q=%d); headline β is the calibrated estimate %.4f (uncalibrated %.4f)",
							calRes.BestQuality, quality, calibrated, calRes.UncalibratedBeta),
					})
				}
			}
		}
	}

	// Implausibly-high β. Genuine F5 tops out near β=0.5 — that is the
	// "full capacity" peak in Fridrich Fig. 2: at k=1 with the message filling
	// every usable coefficient, on average only half the coefficients actually
	// change. Even accounting for shrinkage, real embeds stay below ~0.5; F5
	// physically cannot modify, say, 80% of usable coefficients. So a β in
	// (MaxPlausibleF5Beta, 1] is NOT a heavy embed — it means the crop-recompress
	// cover-histogram reconstruction has DIVERGED for this image (common on
	// small, high-quality, or resized/app-processed carriers like PixelKnot
	// output). We treat it exactly like the >1 saturation case: flag it and
	// suppress the misleading headline k / message length (the per-k candidate
	// hypothesis space is still published below), rather than reporting a
	// confident-but-wrong k=1 fallback.
	if !betaResult.Saturated && betaResult.Beta > MaxPlausibleF5Beta {
		betaResult.Saturated = true
		result.Saturated = true
		result.Warnings = append(result.Warnings, Warning{
			Code: WarningBetaImplausiblyHigh,
			Message: translateWithArgs("warning.beta_implausibly_high",
				"β=%.4f exceeds the F5 full-capacity ceiling (~%.2f) — no real F5 embed modifies this fraction of coefficients; the cover-histogram reconstruction has diverged for this image, so the message length and k are unreliable (see Candidates for the hypothesis space)",
				betaResult.Beta, MaxPlausibleF5Beta),
		})
	}

	// Surface saturation as a public warning so callers that don't read
	// the Saturated boolean still notice their headline numbers are
	// unreliable. This sits alongside the existing high-Q / high-CV
	// warnings in the same Warnings array.
	if betaResult.RawBeta > 1 || betaResult.RawBeta < 0 {
		result.Warnings = append(result.Warnings, Warning{
			Code: WarningBetaSaturated,
			Message: translateWithArgs("warning.beta_saturated",
				"raw β=%.4f outside [0,1] (clamped to %.4f) — cover-image histogram reconstruction has diverged; downstream message-length and k estimates are unreliable",
				betaResult.RawBeta, betaResult.Beta),
		})
	}

	// Estimate message length only when β is in the linear regime. A clean
	// classification means there's no message to measure; β saturation means
	// the cover-histogram reconstruction has diverged and the formula
	// M = W(k)·β·(P-h(1)) returns junk. In both cases we leave
	// result.MessageLength nil rather than reporting a misleading number.
	if !betaResult.IsClean && !betaResult.Saturated {
		a.estimateMessageLength(callLogger, result, betaResult, stegoHists, coverHists, coverTotalP, coverTotalAbsH1)
	} else if !betaResult.IsClean && betaResult.Saturated && a.config.autoMatrixK {
		// Saturation: skip the headline message length but still publish the
		// per-k hypothesis space so analysts can inspect candidates manually.
		a.publishMatrixKCandidates(callLogger, result, betaResult, coverTotalP, coverTotalAbsH1)
	}

	// Final tri-state verdict. This is the court-defensible classification:
	// a hidden payload is asserted ONLY when the reconstruction was reliable
	// AND β crossed the threshold. Every "the reconstruction diverged" case
	// (β saturation, β above the F5 capacity ceiling, or a quality factor
	// outside the reliable range) becomes Inconclusive rather than a false
	// "detected" — this is the fix for the dominant false-positive source on
	// clean web images (re-saved / high-Q / small / resized).
	a.computeVerdict(result, reliability)

	callLogger.Debug("analysis complete",
		"beta", result.Beta, "verdict", string(result.Verdict),
		"is_clean", result.IsClean, "inconclusive", result.Inconclusive)
	return result, nil
}

// computeVerdict sets the tri-state Verdict (and the derived IsClean,
// Inconclusive, InconclusiveReason fields) from the reliability signals
// already computed during analysis. It must run last, after calibration,
// saturation, and implausible-β handling have finalized result.Beta and
// result.Saturated.
//
// Decision order (reliability gate first, classification second):
//  1. Reconstruction unreliable  → VerdictInconclusive (never assert detection)
//  2. β below threshold          → VerdictClean
//  3. otherwise                  → VerdictStego
//
// "Reconstruction unreliable" means any of:
//   - result.Saturated            (raw β fell outside [0,1])
//   - result.Beta > MaxPlausibleF5Beta (above the F5 full-capacity ceiling;
//     no genuine embed modifies that fraction of coefficients)
//   - quality reliability is Unreliable (Q>88), Insufficient (Q≤32), or
//     Unknown (Q undetected) — outside the Fridrich method's validated range.
func (a *analyzer) computeVerdict(result *AnalysisResult, reliability QualityReliability) {
	reason := ""
	switch {
	case result.RawBeta > 1.0:
		// HIGH-side divergence only. A raw β above 1 means the cover-histogram
		// reconstruction diverged upward — it can mask a real embed, so it is
		// genuinely undecidable. A NEGATIVE raw β (saturated low, clamped to 0)
		// is the opposite: it is strong evidence AGAINST embedding (F5 only
		// pushes β up), so it is treated as clean below rather than inconclusive.
		// This is what keeps the common clean-image case out of "inconclusive".
		reason = translate("inconclusive.beta_saturated",
			"cover-histogram reconstruction diverged (β saturated above the valid range)")
	case result.Beta > MaxPlausibleF5Beta:
		reason = translateWithArgs("inconclusive.beta_above_capacity",
			"β=%.4f exceeds the F5 full-capacity ceiling (~%.2f); reconstruction unreliable",
			result.Beta, MaxPlausibleF5Beta)
	case reliability == ReliabilityUnreliable:
		reason = translateWithArgs("inconclusive.quality_high",
			"quality factor %d is outside the reliable range (Q>88); calibration cannot resolve a trustworthy β",
			result.Quality)
	case reliability == ReliabilityInsufficient:
		reason = translateWithArgs("inconclusive.quality_low",
			"quality factor %d is too low for F5 (Q≤32); insufficient AC coefficients to decide",
			result.Quality)
	case reliability == ReliabilityUnknown:
		reason = translate("inconclusive.quality_unknown",
			"quality factor could not be detected; reconstruction reliability cannot be established")
	}

	if reason != "" {
		result.Verdict = VerdictInconclusive
		result.Inconclusive = true
		result.InconclusiveReason = reason
		result.IsClean = false
		result.Warnings = append(result.Warnings, Warning{
			Code:    WarningInconclusive,
			Message: reason,
		})
		return
	}

	// Reliable reconstruction: classify by the threshold. result.IsClean was
	// already set to (β < threshold) upstream; promote it to the verdict.
	if result.IsClean {
		result.Verdict = VerdictClean
	} else {
		result.Verdict = VerdictStego
	}
}

// calculateBeta runs beta estimation and validates the result.
func (a *analyzer) calculateBeta(
	callLogger logger.Logger,
	stegoHists, coverHists []DCTHistogram,
) (*BetaEstimationResult, error) {
	callLogger.Debug("calculating beta", "simple_formula", a.config.useSimpleBeta)
	betaResult, err := a.betaEst.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		return nil, ErrEstimateBeta(err)
	}

	// If WithSimpleBeta() was set, override the per-mode β values with the
	// H(0)-only simple formula. We keep the existing PerModeBetas/RawBetas
	// shape so the rest of the analyzer pipeline (variance, message-length
	// estimator, etc.) doesn't need to change. The simple formula's
	// shrinkage correction is applied at message-length time so the
	// per-mode values here remain comparable to the Fridrich values.
	if a.config.useSimpleBeta {
		applySimpleBetaOverride(betaResult, stegoHists, coverHists)
		callLogger.Debug("simple-β override applied",
			"new_beta", betaResult.Beta,
			"new_raw_beta", betaResult.RawBeta)
	}

	if err := validateBetaResult(betaResult.Beta, betaResult.Confidence); err != nil {
		return nil, err
	}
	callLogger.Debug("beta calculation complete", "beta", betaResult.Beta, "is_clean", betaResult.IsClean)

	return betaResult, nil
}

// applySimpleBetaOverride recomputes the per-mode β values using the
// H(0)-only simple formula and updates the BetaEstimationResult in-place.
// The aggregate Beta / RawBeta / Saturated / IsClean fields are recomputed
// from the new per-mode values. Confidence is left as-is (it's based on
// the same denominator term).
func applySimpleBetaOverride(r *BetaEstimationResult, stegoHists, coverHists []DCTHistogram) {
	if r == nil || len(stegoHists) == 0 || len(coverHists) == 0 {
		return
	}
	clamped := make(map[string]float64, len(r.PerModeBetas))
	raw := make(map[string]float64, len(r.PerModeRawBetas))

	n := len(stegoHists)
	if len(coverHists) < n {
		n = len(coverHists)
	}
	var sumRaw float64
	var validCount int
	var minRaw = math.Inf(1)
	for i := 0; i < n; i++ {
		modeKey := frequencyBandToModeKey(stegoHists[i].FrequencyBand, i)
		simple := estimator.EstimateSimpleBeta(
			toEstimatorHistogram(stegoHists[i]),
			toEstimatorHistogram(coverHists[i]),
		)
		raw[modeKey] = simple
		// Match the legacy per-mode clamp behaviour for the public Beta value.
		c := simple
		if c < 0 {
			c = 0
		}
		if c > 1 {
			c = 1
		}
		clamped[modeKey] = c

		if simple > 0 {
			sumRaw += simple
			validCount++
			if simple < minRaw {
				minRaw = simple
			}
		}
	}

	rawAvg := 0.0
	if validCount > 0 {
		rawAvg = sumRaw / float64(validCount)
	}
	clampedAvg := rawAvg
	if clampedAvg < 0 {
		clampedAvg = 0
	}
	if clampedAvg > 1 {
		clampedAvg = 1
	}
	saturated := rawAvg > 1 || rawAvg < 0

	r.Beta = clampedAvg
	r.RawBeta = rawAvg
	r.PerModeBetas = clamped
	r.PerModeRawBetas = raw
	r.Saturated = saturated
	if validCount > 0 && !math.IsInf(minRaw, 1) {
		r.MinBeta = minRaw
	} else {
		r.MinBeta = 0
	}
	// IsClean uses the same threshold as Fridrich's β.
	r.IsClean = r.Beta < DefaultBetaThreshold
}

// frequencyBandToModeKey is a duplicate of the unexported helper in
// estimator/beta.go's averaging path; we need it here to align the map
// keys between the two β-estimator backends.
//
// FrequencyBand = row*8 + col uses 0-indexed (row, col). The Fridrich paper's
// modes are 1-indexed, so paper mode (k,l) maps to 0-indexed (k-1, l-1):
//
//	Paper (1,2) → 0-indexed (0,1) → band = 0*8+1 = 1  → key "1,2"
//	Paper (2,1) → 0-indexed (1,0) → band = 1*8+0 = 8  → key "2,1"
//	Paper (2,2) → 0-indexed (1,1) → band = 1*8+1 = 9  → key "2,2"
func frequencyBandToModeKey(freqBand, fallbackIndex int) string {
	switch freqBand {
	case FrequencyBandMode12:
		return "1,2"
	case FrequencyBandMode21:
		return "2,1"
	case FrequencyBandMode22:
		return "2,2"
	default:
		// Preserve single-digit semantics: the original built "mode"+the byte
		// '0'+fallbackIndex. Clamp to 0..9 so the arithmetic cannot overflow a
		// rune (gosec G115) and so out-of-range indices fall back to a stable
		// non-digit marker instead of an arbitrary code point.
		if fallbackIndex < 0 || fallbackIndex > 9 {
			return "mode?"
		}
		return "mode" + strconv.Itoa(fallbackIndex)
	}
}

// toEstimatorHistogram converts a root-package DCTHistogram to the
// estimator's local copy of the same struct (no shared types because of
// the import-cycle break).
func toEstimatorHistogram(h DCTHistogram) estimator.DCTHistogram {
	return estimator.DCTHistogram{
		Counts:        h.Counts,
		Component:     h.Component,
		FrequencyBand: h.FrequencyBand,
	}
}

// estimateMessageLength estimates hidden message length for non-clean images,
// adjusting for high beta variance when appropriate. It updates result
// in-place with MessageLength and any additional warnings.
func (a *analyzer) estimateMessageLength(
	callLogger logger.Logger,
	result *AnalysisResult,
	betaResult *BetaEstimationResult,
	stegoHists, coverHists []DCTHistogram,
	coverTotalP, coverTotalAbsH1 int,
) {
	// Fridrich §3.1: "The final value of the parameter β is calculated as
	// an average over selected low-frequency DCT coefficients (k,l) ∈
	// {(1,2),(2,1),(2,2)}." We honour that — using the mean β as the
	// headline estimator. A previous version swapped in MinBeta when
	// per-mode CV exceeded the threshold; that was a systematic
	// under-estimate (MinBeta is by definition the most pessimistic mode)
	// and made the reported message length consistently too small on
	// real images. MinBeta remains in the result as a diagnostic; high
	// variance is still surfaced via WarningHighBetaVariance so callers
	// can flag low-confidence estimates without losing the central value.
	messageBeta := betaResult.Beta
	if betaResult.BetaCV > BetaVarianceCVThreshold {
		callLogger.Debug("high per-mode beta variance",
			"beta_cv", betaResult.BetaCV,
			"avg_beta", betaResult.Beta,
			"min_beta", betaResult.MinBeta,
		)
		result.Warnings = append(result.Warnings, Warning{
			Code: WarningHighBetaVariance,
			Message: translateWithArgs("warning.high_beta_variance",
				"per-mode beta estimates show high variance (CV=%.2f) — message length estimate may be unreliable; see PerModeBetas and MinBeta",
				betaResult.BetaCV),
		})
	}

	// Resolve k. Either honor WithMatrixK literally, or run the synthesised
	// Fridrich §3.3 + Liu Eq. (8) optimal-k inference (WithAutoMatrixK).
	// EstimateOptimalK takes the raw P and h(1) counts directly so it can
	// compute F5's exact embed-side effective capacity
	// (P − h(1)) + ⌊0.49·h(1)⌋ internally — the same capacity, and the same
	// f5.jar k-selection loop (capped at k=7), F5 uses at embed time.
	resolvedK := a.config.matrixK
	var candidates []estimator.MatrixKCandidate
	if a.config.autoMatrixK {
		bestK, allCandidates := estimator.EstimateOptimalK(messageBeta, coverTotalP, coverTotalAbsH1)
		candidates = allCandidates
		if bestK > 0 {
			resolvedK = bestK
		}
		// Detect whether bestK is from the strict self-consistency path or
		// from the FitsCapacity fallback. EstimateOptimalK sets bestK from
		// the largest self-consistent candidate first, then falls back to
		// the largest fits-capacity candidate when none agree. The warning
		// fires for either fallback (no candidate self-consistent).
		strictlySelfConsistent := false
		if bestK > 0 && bestK >= 1 && bestK <= len(allCandidates) {
			strictlySelfConsistent = allCandidates[bestK-1].SelfConsistent
		}
		callLogger.Debug("auto-k inference",
			"hint_k", a.config.matrixK,
			"resolved_k", resolvedK,
			"self_consistent", strictlySelfConsistent,
			"liu_capacity_L", estimator.EffectiveCapacityL(coverTotalP, coverTotalAbsH1))
		if !strictlySelfConsistent {
			result.Warnings = append(result.Warnings, Warning{
				Code: WarningAutoMatrixKNotConsistent,
				Message: translate("warning.auto_matrix_k_not_consistent",
					"no self-consistent k found via F5 (Westfeld) + Liu Eq.(8) inference (β may be saturated); using largest-fits-capacity k for headline estimate, see Candidates for the full hypothesis space"),
			})
		}
	}

	callLogger.Debug("estimating message length", "matrix_k", resolvedK, "message_beta", messageBeta)
	msgEstimate, err := a.msgEst.EstimateMessageLength(
		messageBeta,
		stegoHists,
		coverHists,
		resolvedK,
		coverTotalP,
		coverTotalAbsH1,
	)
	if err != nil {
		callLogger.Debug("message length estimation failed", "error", err.Error())
		return
	}

	if validateErr := validateMessageLengthEstimate(msgEstimate); validateErr != nil {
		callLogger.Debug("message length validation failed", "error", validateErr.Error())
		return
	}

	// Attach the per-k candidate list when auto-k was requested. The
	// SelectOptimalK loop runs against the same coverTotalP / shrinkage
	// the headline estimate uses, so callers can compare the headline pick
	// against the full hypothesis space.
	if len(candidates) > 0 {
		msgEstimate.Candidates = make([]MatrixKCandidate, len(candidates))
		for i, c := range candidates {
			msgEstimate.Candidates[i] = MatrixKCandidate{
				K:                    c.K,
				MessageBits:          c.MessageBits,
				MessageBytes:         c.MessageBytes,
				PayloadBits:          c.PayloadBits,
				PayloadBytes:         c.PayloadBytes,
				ModifiedCoefficients: c.ModifiedCoefficients,
				SelfConsistent:       c.SelfConsistent,
				FitsCapacity:         c.FitsCapacity,
			}
		}
	}

	// Floor-confidence gate. The Fridrich estimator has an intrinsic positive
	// β floor (cover-histogram reconstruction error); below it the headline
	// length and k are dominated by noise and would otherwise be reported as
	// confident-but-wrong numbers. We still populate the figures (callers who
	// lowered WithThreshold below the floor asked to see them) but flag them
	// so the caller knows they are an order-of-magnitude guess, not a number.
	floor := reliableBetaFloor(a.config.coverCrop)
	msgEstimate.ReliableFloor = floor
	msgEstimate.BelowReliableFloor = messageBeta <= floor
	if msgEstimate.BelowReliableFloor {
		result.Warnings = append(result.Warnings, Warning{
			Code: WarningLowBetaFloor,
			Message: translateWithArgs("warning.low_beta_floor",
				"β=%.4f is at/below the method's reliable floor (~%.3f for this crop); the reported message length and k are an order-of-magnitude guess, not a reliable figure",
				messageBeta, floor),
		})
	}

	result.MessageLength = msgEstimate
	callLogger.Debug("message length estimated",
		"bits", msgEstimate.MessageBits, "bytes", msgEstimate.MessageBytes,
		"below_reliable_floor", msgEstimate.BelowReliableFloor)
}

// reliableBetaFloor returns the β value below which the Fridrich crop-recompress
// estimator's cover-histogram reconstruction error dominates the modification
// signal, making message-length and matrix-k estimates unreliable. The floor is
// a property of the crop setting (the dominant bias knob): a 4-px crop (paper
// default) carries the largest positive floor (~0.05), while a 1-px crop roughly
// quarters it (measured median clean β̂ ~0.016, |β̂−β_true| ~0.065). These are
// empirical medians from a Q75/85/95 COCO sweep — see docs/f5_recheck/SUMMARY.md.
func reliableBetaFloor(crop int) float64 {
	switch {
	case crop <= 1:
		return 0.02
	case crop <= 3:
		return 0.035
	default:
		return DefaultReliableBetaFloor
	}
}

// DefaultReliableBetaFloor is the β reliability floor at the paper's default
// 4-pixel crop. Below it, message-length and matrix-k estimates should be
// treated as order-of-magnitude guesses (see WarningLowBetaFloor and
// MessageLengthEstimate.BelowReliableFloor).
const DefaultReliableBetaFloor = 0.05

// MaxPlausibleF5Beta is the largest modification rate a genuine F5 embed can
// produce. Fridrich Fig. 2 places the "full capacity" peak at β=0.5: at k=1
// with the message filling every usable coefficient, matrix encoding still
// only forces a change in ~half of them. Shrinkage adds a little, but real
// embeds do not exceed ~0.5. A measured β above this ceiling therefore signals
// that the crop-recompress cover-histogram reconstruction has DIVERGED for the
// image (small/high-Q/app-processed carriers), not a heavier-than-full embed.
// We set the threshold slightly above 0.5 so a legitimate near-full-capacity
// embed is not falsely flagged.
const MaxPlausibleF5Beta = 0.6

// publishMatrixKCandidates surfaces the per-k hypothesis space when the
// headline message-length estimate is suppressed (β saturated). It runs
// EstimateOptimalK on the clamped β and attaches the candidate slice to a
// stub MessageLengthEstimate so analysts can still inspect what each k would
// imply. MessageBits/MessageBytes on the stub stay zero because the headline
// number would be misleading in this regime.
func (a *analyzer) publishMatrixKCandidates(
	callLogger logger.Logger,
	result *AnalysisResult,
	betaResult *BetaEstimationResult,
	coverTotalP, coverTotalAbsH1 int,
) {
	_, allCandidates := estimator.EstimateOptimalK(betaResult.Beta, coverTotalP, coverTotalAbsH1)
	if len(allCandidates) == 0 {
		return
	}
	// MatrixEmbeddingK = 0 means "undetermined". β has diverged/saturated, so
	// there is NO reliable headline k or message length — reporting the config
	// default (k=1) and a derived size here would be a fabricated, misleading
	// number. Callers get k=0 + zero sizes + BelowReliableFloor=true, and can
	// inspect Candidates for the full per-k hypothesis space if they want it.
	stub := &MessageLengthEstimate{
		MatrixEmbeddingK:     0,
		ModificationRate:     betaResult.Beta,
		UsableCoefficients:   coverTotalP,
		ModifiedCoefficients: 0,
		ReliableFloor:        reliableBetaFloor(a.config.coverCrop),
		BelowReliableFloor:   true,
		Candidates:           make([]MatrixKCandidate, len(allCandidates)),
	}
	for i, c := range allCandidates {
		stub.Candidates[i] = MatrixKCandidate{
			K:                    c.K,
			MessageBits:          c.MessageBits,
			MessageBytes:         c.MessageBytes,
			ModifiedCoefficients: c.ModifiedCoefficients,
			SelfConsistent:       c.SelfConsistent,
			FitsCapacity:         c.FitsCapacity,
		}
	}
	result.MessageLength = stub
	callLogger.Debug("β saturated — published matrix-k candidates without headline message length",
		"candidates", len(allCandidates))
}

// =============================================================================
// Quality Reliability Assessment
// =============================================================================

func assessQualityReliability(quality int) QualityReliability {
	switch {
	case quality <= 0:
		return ReliabilityUnknown
	case quality <= QualityInsufficientMax:
		return ReliabilityInsufficient
	case quality < QualityOptimalMin:
		return ReliabilityDegraded
	case quality <= QualityOptimalMax:
		return ReliabilityOptimal
	default:
		return ReliabilityUnreliable
	}
}

func generateQualityWarnings(quality int, reliability QualityReliability) []Warning {
	switch reliability {
	case ReliabilityInsufficient:
		return []Warning{{
			Code:    WarningInsufficientCoefficients,
			Message: translateWithArgs("warning.insufficient_coefficients", "quality factor %d is too low for F5 steganography — insufficient non-zero AC coefficients for meaningful analysis", quality),
		}}
	case ReliabilityDegraded:
		if quality < QualityDegradedMin+10 {
			return []Warning{{
				Code:    WarningQualityVeryLow,
				Message: translateWithArgs("warning.quality_very_low", "quality factor %d is well below the reliable range (Q=60-88) — detection accuracy is significantly reduced", quality),
			}}
		}
		return []Warning{{
			Code:    WarningQualityLow,
			Message: translateWithArgs("warning.quality_low", "quality factor %d is below the reliable range (Q=60-88) — detection may be less accurate", quality),
		}}
	case ReliabilityUnreliable:
		return []Warning{{
			Code:    WarningQualityHigh,
			Message: translateWithArgs("warning.quality_high", "quality factor %d is too high for reliable estimation (Q>88) — sparse high-frequency histograms and near-lossless compression limits statistical signal", quality),
		}}
	case ReliabilityUnknown:
		return []Warning{{
			Code:    WarningQualityUnknown,
			Message: translate("warning.quality_unknown", "quality factor could not be detected — results should be treated with caution"),
		}}
	default:
		return nil
	}
}

func qualityConfidenceMultiplier(quality int) float64 {
	switch {
	case quality <= 0:
		return confidenceMultiplierUnknown
	case quality <= QualityInsufficientMax:
		return confidenceMultiplierInsufficient
	case quality < QualityDegradedMin+10:
		return confidenceMultiplierVeryLow
	case quality < QualityOptimalMin:
		return confidenceMultiplierDegraded
	case quality <= QualityOptimalMax:
		return 1.0
	default:
		return confidenceMultiplierUnreliable
	}
}

func normalizeConfidence(rawConfidence float64) float64 {
	if rawConfidence <= 0 || math.IsNaN(rawConfidence) || math.IsInf(rawConfidence, 0) {
		return 0.0
	}
	normalized := math.Log10(1.0+rawConfidence) / confidenceNormalizationDivisor
	return ClampConfidence(normalized)
}

// =============================================================================
// Quality Confidence Constants
// =============================================================================

// Quality confidence multipliers scale the raw confidence value based on the
// detected JPEG quality factor. The Fridrich steganalysis method's accuracy
// depends on quality: the optimal range (Q=60-88) receives full confidence,
// while quality factors outside this range receive reduced multipliers that
// reflect lower detection reliability.
const (
	// confidenceMultiplierUnknown is the confidence multiplier when quality
	// could not be detected (Q<=0). Results are highly uncertain.
	confidenceMultiplierUnknown = 0.1

	// confidenceMultiplierInsufficient is the confidence multiplier when quality
	// is too low for F5 embedding (Q<=32). Detection is not meaningful.
	confidenceMultiplierInsufficient = 0.0

	// confidenceMultiplierVeryLow is the confidence multiplier when quality
	// is well below the reliable range (Q=33-42). Detection accuracy is
	// significantly reduced.
	confidenceMultiplierVeryLow = 0.3

	// confidenceMultiplierDegraded is the confidence multiplier when quality
	// is below the optimal range (Q=43-59). Detection works but with
	// reduced accuracy.
	confidenceMultiplierDegraded = 0.6

	// confidenceMultiplierUnreliable is the confidence multiplier when quality
	// is too high for reliable calibration (Q>=92). Near-lossless compression
	// limits the statistical signal.
	confidenceMultiplierUnreliable = 0.4
)

// confidenceNormalizationDivisor is the divisor used in normalizeConfidence
// to scale log10(1 + rawConfidence) into the [0, 1] range. The value 7.0
// was empirically chosen so that a denominator magnitude of ~10^7 (typical
// for a 640x480 JPEG) maps to confidence ~1.0.
const confidenceNormalizationDivisor = 7.0

// eoiSearchLimit is the maximum number of trailing bytes to scan when
// searching for the JPEG EOI (End of Image) marker. Some JPEG encoders
// append padding bytes after the EOI marker; scanning the last 16 bytes
// handles common cases without excessive search.
const eoiSearchLimit = 16

// =============================================================================
// JPEG Validation Constants
// =============================================================================

// MinImageSize is the minimum valid JPEG image size in bytes.
const MinImageSize = 10

// JPEG marker constants used by validateInput.
const (
	markerSOI = 0xD8 // Start of Image
	markerEOI = 0xD9 // End of Image
	markerFF  = 0xFF // Marker prefix byte
)

// hasEOIMarker checks if the JPEG data contains an EOI (End of Image) marker.
func hasEOIMarker(data []byte) bool {
	if len(data) < 2 {
		return false
	}

	if data[len(data)-2] == markerFF && data[len(data)-1] == markerEOI {
		return true
	}

	searchLimit := eoiSearchLimit
	if searchLimit > len(data)-1 {
		searchLimit = len(data) - 1
	}

	for i := len(data) - 2; i >= len(data)-searchLimit-1 && i >= 0; i-- {
		if data[i] == markerFF && i+1 < len(data) && data[i+1] == markerEOI {
			return true
		}
	}

	return false
}

// =============================================================================
// Input Validation
// =============================================================================

func validateInput(imageData []byte) error {
	if imageData == nil {
		return ErrImageNil()
	}

	if len(imageData) == 0 {
		return ErrImageEmpty()
	}

	if len(imageData) > MaxImageSize {
		return ErrImageTooLarge(len(imageData), MaxImageSize)
	}

	if len(imageData) < MinImageSize {
		return ErrImageTooSmall(len(imageData), MinImageSize)
	}

	if imageData[0] != markerFF || imageData[1] != markerSOI {
		return ErrMissingSOI()
	}

	if !hasEOIMarker(imageData) {
		return ErrMissingEOI()
	}

	format, formatErr := jpeg.DetectFormat(imageData)
	if formatErr == nil && format.IsProgressive() {
		return ErrNotBaselineJPEG()
	}

	return nil
}

// =============================================================================
// Validation Helpers
// =============================================================================
//
// These functions provide dimension and parameter validation. They delegate to
// the codec sub-package where appropriate and are used by root-level code.
// Errors from codec are wrapped to return *steganalysis.Error types.
// =============================================================================

// MaxImageDimension is the maximum supported image dimension (width or height).
// Re-exported from codec for root-level access.
const MaxImageDimension = codec.MaxImageDimension

// MaxPixelCount is the maximum total number of pixels (width * height) allowed.
// Re-exported from codec for root-level access.
const MaxPixelCount = codec.MaxPixelCount

// safeMul performs safe multiplication of two integers, checking for overflow.
func safeMul(a, b int) (int, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}

	switch {
	case a > 0 && b > 0:
		if a > math.MaxInt/b {
			return 0, false
		}
	case a < 0 && b < 0:
		if a < math.MaxInt/b {
			return 0, false
		}
	case a < 0:
		if a < math.MinInt/b {
			return 0, false
		}
	default:
		if b < math.MinInt/a {
			return 0, false
		}
	}

	return a * b, true
}

// safeMul3 performs safe multiplication of three integers, checking for overflow.
func safeMul3(a, b, c int) (int, bool) {
	product, ok := safeMul(a, b)
	if !ok {
		return 0, false
	}
	return safeMul(product, c)
}

// checkDimensionOverflow validates image dimensions and checks for integer overflow.
// Wraps codec.CheckDimensionOverflow errors into *steganalysis.Error.
func checkDimensionOverflow(width, height, channels int) error {
	err := codec.CheckDimensionOverflow(width, height, channels)
	if err != nil {
		return wrapCodecErr(err)
	}
	return nil
}

// checkBufferLength validates that a pixel buffer has the expected length.
func checkBufferLength(bufferLen, width, height, channels int) error {
	if err := checkDimensionOverflow(width, height, channels); err != nil {
		return err
	}

	expectedLen := width * height * channels
	if bufferLen != expectedLen {
		return ErrPixelLengthMismatch(bufferLen, expectedLen, width, height)
	}

	return nil
}

// validateEpsilon validates the epsilon parameter for blur operations.
func validateEpsilon(epsilon float64) error {
	if math.IsNaN(epsilon) || math.IsInf(epsilon, 0) {
		return ErrInvalidEpsilon(epsilon)
	}
	if epsilon < 0 || epsilon > 1 {
		return ErrInvalidEpsilon(epsilon)
	}
	return nil
}

// validateQuality validates the JPEG quality parameter.
func validateQuality(quality int) error {
	if quality < MinQualityFactor || quality > MaxQualityFactor {
		return ErrQualityOutOfRange()
	}
	return nil
}

// validateCropSize validates crop size against image dimensions.
func validateCropSize(cropSize, width, height int) error {
	if cropSize < 0 {
		return ErrNegativeCropSize()
	}

	doubleCrop, ok := safeMul(2, cropSize)
	if !ok {
		return ErrCropTooLarge(cropSize, width, height)
	}

	if doubleCrop >= width || doubleCrop >= height {
		return ErrCropTooLarge(cropSize, width, height)
	}

	return nil
}

// =============================================================================
// Codec Adapter Wrappers
// =============================================================================
//
// These wrappers bridge the codec sub-package's types and errors to the root
// package's interface contracts. The codec package is self-contained (no import
// of root) and returns its own error types (*codec.Error). These wrappers
// convert codec errors to *steganalysis.Error for backward compatibility with
// existing consumers and tests.
// =============================================================================

// wrapCodecErr converts a *codec.Error to a *steganalysis.Error by mapping
// the codec error code to the appropriate root error code and constructor.
// If the error is not a *codec.Error, it is wrapped as ErrExtractionFailed.
func wrapCodecErr(err error) error {
	if err == nil {
		return nil
	}

	var ce *codec.Error
	if !errors.As(err, &ce) {
		return WrapError(ErrExtractionFailed, err.Error(), err)
	}

	switch ce.Code {
	case codec.ErrCodeDecodeFailed:
		return ErrDecodeFailed(ce.Cause)
	case codec.ErrCodeNotBaseline:
		return ErrNotBaselineJPEG()
	case codec.ErrCodeInvalidDimensions:
		return ErrInvalidImageDimensions()
	case codec.ErrCodeNilPixelData:
		return ErrNilPixelData()
	case codec.ErrCodeInvalidDimensionsChannels:
		return ErrInvalidDimensionsOrChannels()
	case codec.ErrCodePixelLengthMismatch:
		return &Error{Code: ErrExtractionFailed, Message: ce.Message}
	case codec.ErrCodeQualityOutOfRange:
		return ErrQualityOutOfRange()
	case codec.ErrCodeEncoderQualityFailed:
		return ErrEncoderQualityFailed(ce.Cause)
	case codec.ErrCodeEncodingFailed:
		return ErrEncodingFailed(ce.Cause)
	case codec.ErrCodeNilRGBPixels:
		return ErrNilRGBPixels()
	case codec.ErrCodeNilYCbCrPixels:
		return ErrNilYCbCrPixels()
	case codec.ErrCodeNegativeCropSize:
		return ErrNegativeCropSize()
	case codec.ErrCodeCropTooLarge:
		return &Error{Code: ErrExtractionFailed, Message: ce.Message}
	case codec.ErrCodeCoeffExtraction:
		return ErrCoeffExtraction(ce.Cause)
	case codec.ErrCodeNilEncoder:
		return ErrNilEncoder()
	case codec.ErrCodeDimensionOverflow:
		return &Error{Code: ErrExtractionFailed, Message: ce.Message}
	case codec.ErrCodeDimensionTooLarge:
		return &Error{Code: ErrValidationFailed, Message: ce.Message}
	case codec.ErrCodeInvalidEpsilon:
		return &Error{Code: ErrValidationFailed, Message: ce.Message}
	case codec.ErrCodeInvalidChannels:
		return &Error{Code: ErrExtractionFailed, Message: ce.Message}
	case codec.ErrCodePixelCountTooLarge:
		return &Error{Code: ErrValidationFailed, Message: ce.Message}
	default:
		return WrapError(ErrExtractionFailed, ce.Message, ce.Cause)
	}
}

// jpegCodecWrapper wraps codec.JPEGCodec and converts errors to root types.
type jpegCodecWrapper struct {
	inner codec.JPEGCodec
}

// Decode delegates to the inner codec and converts errors.
func (w *jpegCodecWrapper) Decode(data []byte) (pixels []byte, width, height int, err error) {
	pixels, width, height, err = w.inner.Decode(data)
	if err != nil {
		return nil, 0, 0, wrapCodecErr(err)
	}
	return pixels, width, height, nil
}

// Encode delegates to the inner codec and converts errors.
func (w *jpegCodecWrapper) Encode(pixels []byte, width, height, quality int) ([]byte, error) {
	data, err := w.inner.Encode(pixels, width, height, quality)
	if err != nil {
		return nil, wrapCodecErr(err)
	}
	return data, nil
}

// QualityFactor delegates to the inner codec.
func (w *jpegCodecWrapper) QualityFactor() int {
	return w.inner.QualityFactor()
}

// IsBaseline delegates to the inner codec.
func (w *jpegCodecWrapper) IsBaseline() bool {
	return w.inner.IsBaseline()
}

// QuantizationTables delegates to the inner codec, exposing the last decoded
// image's actual quantization tables (zigzag order). This satisfies the
// estimator's optional table-aware codec capability so the cover-histogram
// re-compression can reuse the stego's real tables (Fridrich §3.2).
func (w *jpegCodecWrapper) QuantizationTables() (luma, chroma []int) {
	return w.inner.QuantizationTables()
}

// EncodeWithTables delegates to the inner codec, re-compressing with explicit
// zigzag-order quantization tables instead of a scalar-quality-derived
// standard table.
func (w *jpegCodecWrapper) EncodeWithTables(
	pixels []byte, width, height, fallbackQuality int,
	lumaTable, chromaTable []int,
) ([]byte, error) {
	data, err := w.inner.EncodeWithTables(pixels, width, height, fallbackQuality, lumaTable, chromaTable)
	if err != nil {
		return nil, wrapCodecErr(err)
	}
	return data, nil
}

// coeffExtractorWrapper wraps codec.CoefficientExtractor and converts both
// types (codec.DCTCoefficient -> root DCTCoefficient) and errors.
type coeffExtractorWrapper struct {
	inner codec.CoefficientExtractor
}

// Extract delegates to the inner extractor, converts coefficient types and errors.
func (w *coeffExtractorWrapper) Extract(data []byte) ([]DCTCoefficient, error) {
	codecCoeffs, err := w.inner.Extract(data)
	if err != nil {
		return nil, wrapCodecErr(err)
	}
	coeffs := make([]DCTCoefficient, len(codecCoeffs))
	for i, cc := range codecCoeffs {
		coeffs[i] = DCTCoefficient{
			Value:     cc.Value,
			Row:       cc.Row,
			Col:       cc.Col,
			Component: cc.Component,
		}
	}
	return coeffs, nil
}

// imageProcessorWrapper wraps codec.ImageProcessor and converts errors.
type imageProcessorWrapper struct {
	inner codec.ImageProcessor
}

// ConvertToYCbCr delegates and converts errors.
func (w *imageProcessorWrapper) ConvertToYCbCr(rgbPixels []byte, width, height int) ([]byte, error) {
	result, err := w.inner.ConvertToYCbCr(rgbPixels, width, height)
	if err != nil {
		return nil, wrapCodecErr(err)
	}
	return result, nil
}

// ConvertToRGB delegates and converts errors.
func (w *imageProcessorWrapper) ConvertToRGB(ycbcrPixels []byte, width, height int) ([]byte, error) {
	result, err := w.inner.ConvertToRGB(ycbcrPixels, width, height)
	if err != nil {
		return nil, wrapCodecErr(err)
	}
	return result, nil
}

// CropImage delegates and converts errors.
func (w *imageProcessorWrapper) CropImage(pixels []byte, width, height, channels, cropSize int) (
	cropped []byte, croppedWidth, croppedHeight int, err error,
) {
	result, newW, newH, err := w.inner.CropImage(pixels, width, height, channels, cropSize)
	if err != nil {
		return nil, 0, 0, wrapCodecErr(err)
	}
	return result, newW, newH, nil
}

// ApplyBlur delegates and converts errors.
func (w *imageProcessorWrapper) ApplyBlur(pixels []byte, width, height, channels int, epsilon float64) (
	[]byte, error,
) {
	result, err := w.inner.ApplyBlur(pixels, width, height, channels, epsilon)
	if err != nil {
		return nil, wrapCodecErr(err)
	}
	return result, nil
}

// =============================================================================
// Codec Factory Functions
// =============================================================================

// NewJPEGCodec creates a new JPEGCodec adapter wrapping the codec sub-package.
// Errors from the underlying codec are converted to *steganalysis.Error.
func NewJPEGCodec() JPEGCodec {
	return &jpegCodecWrapper{inner: codec.NewJPEGCodec()}
}

// NewCoefficientExtractor creates a new CoefficientExtractor wrapping the codec
// sub-package. Converts codec.DCTCoefficient to steganalysis.DCTCoefficient and
// codec errors to *steganalysis.Error.
func NewCoefficientExtractor() CoefficientExtractor {
	return &coeffExtractorWrapper{inner: codec.NewCoefficientExtractor()}
}

// NewImageProcessor creates a new ImageProcessor wrapping the codec sub-package.
// Errors from the underlying codec are converted to *steganalysis.Error.
func NewImageProcessor() ImageProcessor {
	return &imageProcessorWrapper{inner: codec.NewImageProcessor()}
}

// =============================================================================
// Estimator Adapter Wrappers
// =============================================================================
//
// These wrappers bridge the estimator sub-package's types and errors to the
// root package's type system. The estimator package is self-contained (no import
// of root) and uses its own local types. These wrappers convert between root
// types (steganalysis.DCTHistogram, etc.) and estimator types (estimator.DCTHistogram,
// etc.), following the same pattern as the codec wrappers above.
// =============================================================================

// toEstimatorHistograms converts root DCTHistograms to estimator DCTHistograms.
func toEstimatorHistograms(hists []DCTHistogram) []estimator.DCTHistogram {
	result := make([]estimator.DCTHistogram, len(hists))
	for i, h := range hists {
		result[i] = estimator.DCTHistogram{
			Counts:        h.Counts,
			Component:     h.Component,
			FrequencyBand: h.FrequencyBand,
		}
	}
	return result
}

// fromEstimatorHistograms converts estimator DCTHistograms to root DCTHistograms.
func fromEstimatorHistograms(hists []estimator.DCTHistogram) []DCTHistogram {
	result := make([]DCTHistogram, len(hists))
	for i, h := range hists {
		result[i] = DCTHistogram{
			Counts:        h.Counts,
			Component:     h.Component,
			FrequencyBand: h.FrequencyBand,
		}
	}
	return result
}

// toEstimatorCoefficients converts root DCTCoefficients to estimator DCTCoefficients.
func toEstimatorCoefficients(coeffs []DCTCoefficient) []estimator.DCTCoefficient {
	result := make([]estimator.DCTCoefficient, len(coeffs))
	for i, c := range coeffs {
		result[i] = estimator.DCTCoefficient{
			Value:     c.Value,
			Row:       c.Row,
			Col:       c.Col,
			Component: c.Component,
		}
	}
	return result
}

// fromEstimatorBetaResult converts an estimator BetaEstimationResult to root type.
func fromEstimatorBetaResult(r *estimator.BetaEstimationResult) *BetaEstimationResult {
	if r == nil {
		return nil
	}
	return &BetaEstimationResult{
		Beta:            r.Beta,
		RawBeta:         r.RawBeta,
		PerModeBetas:    r.PerModeBetas,
		PerModeRawBetas: r.PerModeRawBetas,
		Saturated:       r.Saturated,
		Confidence:      r.Confidence,
		IsClean:         r.IsClean,
		MinBeta:         r.MinBeta,
		BetaCV:          r.BetaCV,
	}
}

// fromEstimatorMessageLength converts an estimator MessageLengthEstimate to root type.
func fromEstimatorMessageLength(m *estimator.MessageLengthEstimate) *MessageLengthEstimate {
	if m == nil {
		return nil
	}
	out := &MessageLengthEstimate{
		MessageBits:               m.MessageBits,
		MessageBytes:              m.MessageBytes,
		PayloadBits:               m.PayloadBits,
		PayloadBytes:              m.PayloadBytes,
		UsableCoefficients:        m.UsableCoefficients,
		ModifiedCoefficients:      m.ModifiedCoefficients,
		MatrixEmbeddingK:          m.MatrixEmbeddingK,
		MatrixEmbeddingEfficiency: m.MatrixEmbeddingEfficiency,
		ShrinkageProbability:      m.ShrinkageProbability,
		ModificationRate:          m.ModificationRate,
	}
	if len(m.Candidates) > 0 {
		out.Candidates = make([]MatrixKCandidate, len(m.Candidates))
		for i, c := range m.Candidates {
			out.Candidates[i] = MatrixKCandidate{
				K:                    c.K,
				MessageBits:          c.MessageBits,
				MessageBytes:         c.MessageBytes,
				PayloadBits:          c.PayloadBits,
				PayloadBytes:         c.PayloadBytes,
				ModifiedCoefficients: c.ModifiedCoefficients,
				SelfConsistent:       c.SelfConsistent,
				FitsCapacity:         c.FitsCapacity,
			}
		}
	}
	return out
}

// wrapEstimatorErr converts estimator error types to *steganalysis.Error.
func wrapEstimatorErr(err error) error {
	if err == nil {
		return nil
	}

	var ee *estimator.Error
	if errors.As(err, &ee) {
		switch ee.Code {
		case estimator.ErrCodeEmptyHistograms:
			return ErrEmptyHistograms()
		case estimator.ErrCodeMatrixKOutOfRange:
			return ErrMatrixKOutOfRange()
		default:
			return WrapError(ErrExtractionFailed, ee.Message, ee)
		}
	}

	var pe *estimator.PipelineError
	if errors.As(err, &pe) {
		switch pe.Step {
		case "extract_stego_coefficients":
			return ErrExtractStegoCoefficients(pe.Cause)
		case "decode_stego_image":
			return ErrDecodeStegoImage(pe.Cause)
		case "convert_to_ycbcr":
			return ErrConvertToYCbCr(pe.Cause)
		case "crop_image":
			return ErrCropImage(pe.Cause)
		case "apply_blur":
			return ErrApplyBlur(pe.Cause)
		case "convert_to_rgb":
			return ErrConvertToRGB(pe.Cause)
		case "recompress":
			return ErrRecompress(pe.Cause)
		case "extract_cover_coefficients":
			return ErrExtractCoverCoefficients(pe.Cause)
		default:
			return WrapError(ErrExtractionFailed, pe.Error(), pe.Cause)
		}
	}

	return WrapError(ErrExtractionFailed, err.Error(), err)
}

// estimatorCoeffExtractorAdapter wraps a root CoefficientExtractor to satisfy
// the estimator.CoefficientExtractor interface. It converts root DCTCoefficient
// types to estimator DCTCoefficient types.
type estimatorCoeffExtractorAdapter struct {
	inner CoefficientExtractor
}

// Extract delegates to the inner extractor and converts coefficient types.
func (a *estimatorCoeffExtractorAdapter) Extract(data []byte) ([]estimator.DCTCoefficient, error) {
	rootCoeffs, err := a.inner.Extract(data)
	if err != nil {
		return nil, err
	}
	return toEstimatorCoefficients(rootCoeffs), nil
}

// betaEstimatorWrapper wraps estimator.BetaEstimator and converts types.
type betaEstimatorWrapper struct {
	inner estimator.BetaEstimator
}

// EstimateBeta delegates and converts types.
func (w *betaEstimatorWrapper) EstimateBeta(stegoHistograms, coverHistograms []DCTHistogram) (*BetaEstimationResult, error) {
	result, err := w.inner.EstimateBeta(
		toEstimatorHistograms(stegoHistograms),
		toEstimatorHistograms(coverHistograms),
	)
	if err != nil {
		return nil, wrapEstimatorErr(err)
	}
	return fromEstimatorBetaResult(result), nil
}

// EstimateBetaForMode delegates and converts types.
func (w *betaEstimatorWrapper) EstimateBetaForMode(stegoHist, coverHist DCTHistogram) (beta, confidence float64, err error) {
	return w.inner.EstimateBetaForMode(
		estimator.DCTHistogram{Counts: stegoHist.Counts, Component: stegoHist.Component, FrequencyBand: stegoHist.FrequencyBand},
		estimator.DCTHistogram{Counts: coverHist.Counts, Component: coverHist.Component, FrequencyBand: coverHist.FrequencyBand},
	)
}

// histogramEstimatorWrapper wraps estimator.HistogramEstimator and converts types.
type histogramEstimatorWrapper struct {
	inner estimator.HistogramEstimator
}

// EstimateCoverHistogram delegates and converts types.
//
//nolint:gocritic // tooManyResultsChecker: 6 returns required by algorithm interface contract
func (w *histogramEstimatorWrapper) EstimateCoverHistogram(stegoImage []byte) (
	stegoHistograms []DCTHistogram,
	coverHistograms []DCTHistogram,
	quality int,
	coverTotalP int,
	coverTotalAbsH1 int,
	err error,
) {
	estStegoHists, estCoverHists, q, p, h1, err := w.inner.EstimateCoverHistogram(stegoImage)
	if err != nil {
		return nil, nil, 0, 0, 0, wrapEstimatorErr(err)
	}
	return fromEstimatorHistograms(estStegoHists), fromEstimatorHistograms(estCoverHists), q, p, h1, nil
}

// messageLengthEstimatorWrapper wraps estimator.MessageLengthEstimator and converts types.
type messageLengthEstimatorWrapper struct {
	inner estimator.MessageLengthEstimator
}

// EstimateMessageLength delegates and converts types.
func (w *messageLengthEstimatorWrapper) EstimateMessageLength(
	beta float64,
	stegoHistograms, coverHistograms []DCTHistogram,
	matrixK int,
	coverTotalP int,
	coverTotalAbsH1 int,
) (*MessageLengthEstimate, error) {
	result, err := w.inner.EstimateMessageLength(
		beta,
		toEstimatorHistograms(stegoHistograms),
		toEstimatorHistograms(coverHistograms),
		matrixK,
		coverTotalP,
		coverTotalAbsH1,
	)
	if err != nil {
		return nil, wrapEstimatorErr(err)
	}
	return fromEstimatorMessageLength(result), nil
}

// CalculateMatrixEfficiency delegates to the inner estimator.
func (w *messageLengthEstimatorWrapper) CalculateMatrixEfficiency(k int) (float64, error) {
	eff, err := w.inner.CalculateMatrixEfficiency(k)
	if err != nil {
		return 0, wrapEstimatorErr(err)
	}
	return eff, nil
}

// =============================================================================
// Estimator Factory Functions
// =============================================================================
//
// These factory functions provide backward compatibility for root-level code
// and tests that previously created estimators directly. They delegate to the
// estimator sub-package and wrap the results in root type adapters.
// =============================================================================

// NewBetaEstimator creates a new beta estimator with the default threshold.
// The implementation lives in the estimator sub-package; this wrapper converts
// between root and estimator types.
func NewBetaEstimator() BetaEstimator {
	return &betaEstimatorWrapper{inner: estimator.NewBetaEstimator()}
}

// NewBetaEstimatorWithThreshold creates a beta estimator with a custom threshold.
// The implementation lives in the estimator sub-package; this wrapper converts
// between root and estimator types.
func NewBetaEstimatorWithThreshold(threshold float64) BetaEstimator {
	return &betaEstimatorWrapper{inner: estimator.NewBetaEstimatorWithThreshold(threshold)}
}

// NewHistogramEstimator creates a new histogram estimator with the required dependencies.
// The implementation lives in the estimator sub-package; this wrapper converts
// between root and estimator types.
func NewHistogramEstimator(
	jpegCodec JPEGCodec,
	imageProc ImageProcessor,
	coeffExtract CoefficientExtractor,
) HistogramEstimator {
	return &histogramEstimatorWrapper{
		inner: estimator.NewHistogramEstimator(
			jpegCodec,
			imageProc,
			&estimatorCoeffExtractorAdapter{inner: coeffExtract},
		),
	}
}

// NewMessageLengthEstimator creates a new message length estimator.
// The implementation lives in the estimator sub-package; this wrapper converts
// between root and estimator types.
func NewMessageLengthEstimator() MessageLengthEstimator {
	return &messageLengthEstimatorWrapper{inner: estimator.NewMessageLengthEstimator()}
}

// =============================================================================
// Estimator Convenience Functions (backward compatibility)
// =============================================================================
//
// These functions delegate to the estimator sub-package for logic that was
// previously defined at root. They maintain backward compatibility for root
// tests and for calibration code that references them.
// =============================================================================

// CountNonZeroACCoefficients counts all non-zero luminance AC coefficients.
// Delegates to estimator.CountNonZeroACCoefficients with type conversion.
func CountNonZeroACCoefficients(coeffs []DCTCoefficient) (totalNonZero, totalAbsH1 int) {
	return estimator.CountNonZeroACCoefficients(toEstimatorCoefficients(coeffs))
}

// buildHistograms creates per-frequency-mode DCT histograms from coefficient data.
// Delegates to estimator.BuildHistograms with type conversion.
func buildHistograms(coeffs []DCTCoefficient, width, height int) []DCTHistogram {
	return fromEstimatorHistograms(estimator.BuildHistograms(toEstimatorCoefficients(coeffs), width, height))
}

// buildModeHistogram creates a DCT histogram for a specific frequency mode.
// Delegates to estimator.BuildModeHistogram with type conversion. The row
// parameter mirrors estimator.BuildModeHistogram's (row,col) signature and is
// exercised with row=1 by the backward-compat tests in this package
// (steganalysis_test.go); keeping it preserves the symmetric (row,col) call
// shape callers expect even though current call sites all pass row=1.
//
//nolint:unparam // row preserves the (row,col) signature relied on by tests.
func buildModeHistogram(coeffs []DCTCoefficient, row, col int) DCTHistogram {
	estHist := estimator.BuildModeHistogram(toEstimatorCoefficients(coeffs), row, col)
	return DCTHistogram{
		Counts:        estHist.Counts,
		Component:     estHist.Component,
		FrequencyBand: estHist.FrequencyBand,
	}
}

// modeKey generates a mode key string for unknown frequency bands.
// Backward-compatible wrapper; delegates to estimator-local logic.
func modeKey(index int) string {
	if index >= 0 && index <= 9 {
		return "mode" + string(rune('0'+index))
	}
	return "mode"
}

// messageLengthEstimatorImpl provides backward compatibility for tests that
// create the message length estimator struct directly.
type messageLengthEstimatorImpl struct {
	inner *messageLengthEstimatorWrapper
}

// EstimateMessageLength delegates to the wrapped estimator.
func (e *messageLengthEstimatorImpl) EstimateMessageLength(
	beta float64,
	stegoHistograms, coverHistograms []DCTHistogram,
	matrixK int,
	coverTotalP int,
	coverTotalAbsH1 int,
) (*MessageLengthEstimate, error) {
	return e.ensureInner().EstimateMessageLength(beta, stegoHistograms, coverHistograms, matrixK, coverTotalP, coverTotalAbsH1)
}

// CalculateMatrixEfficiency delegates to the wrapped estimator.
func (e *messageLengthEstimatorImpl) CalculateMatrixEfficiency(k int) (float64, error) {
	return e.ensureInner().CalculateMatrixEfficiency(k)
}

// estimateShrinkageProbability provides backward compatibility for tests. The
// (float64, error) signature mirrors
// internal/estimator.messageLengthEstimatorImpl.estimateShrinkageProbability and
// is asserted on by steganalysis_test.go, which checks the returned error; the
// error is always nil today but the signature is part of the backward-compat
// contract those tests rely on.
//
//nolint:unparam // error return is part of the test-facing backward-compat API.
func (e *messageLengthEstimatorImpl) estimateShrinkageProbability(globalAbsH1, globalP int) (float64, error) {
	if globalP == 0 {
		return 0, nil
	}
	return ClampShrinkage(float64(globalAbsH1) / float64(globalP)), nil
}

// ensureInner lazily creates the inner wrapper if nil.
func (e *messageLengthEstimatorImpl) ensureInner() *messageLengthEstimatorWrapper {
	if e.inner == nil {
		e.inner = &messageLengthEstimatorWrapper{inner: estimator.NewMessageLengthEstimator()}
	}
	return e.inner
}

// =============================================================================
// Calibration Adapter Wrappers
// =============================================================================
//
// These wrappers bridge the calibration sub-package's types and errors to the
// root package's type system. The calibration package is self-contained (no import
// of root) and uses its own local types. These wrappers convert between root
// types (steganalysis.DCTHistogram, etc.) and calibration types (calibration.DCTHistogram,
// etc.), following the same pattern as the estimator wrappers above.
// =============================================================================

// toCalibrationHistograms converts root DCTHistograms to calibration DCTHistograms.
func toCalibrationHistograms(hists []DCTHistogram) []calibration.DCTHistogram {
	result := make([]calibration.DCTHistogram, len(hists))
	for i, h := range hists {
		result[i] = calibration.DCTHistogram{
			Counts:        h.Counts,
			Component:     h.Component,
			FrequencyBand: h.FrequencyBand,
		}
	}
	return result
}

// fromCalibrationHistograms converts calibration DCTHistograms to root DCTHistograms.
func fromCalibrationHistograms(hists []calibration.DCTHistogram) []DCTHistogram {
	result := make([]DCTHistogram, len(hists))
	for i, h := range hists {
		result[i] = DCTHistogram{
			Counts:        h.Counts,
			Component:     h.Component,
			FrequencyBand: h.FrequencyBand,
		}
	}
	return result
}

// fromCalibrationResult converts a calibration CalibrationResult to root type.
func fromCalibrationResult(r *calibration.Result) *CalibrationResult {
	if r == nil {
		return nil
	}
	return &CalibrationResult{
		BestQuality:        r.BestQuality,
		CalibratedBeta:     r.CalibratedBeta,
		UncalibratedBeta:   r.UncalibratedBeta,
		QualityDistances:   r.QualityDistances,
		IsDoubleCompressed: r.IsDoubleCompressed,
		Confidence:         r.Confidence,
	}
}

// wrapCalibrationErr converts a *calibration.Error to a *steganalysis.Error
// by mapping the calibration error code to the appropriate root error code.
// If the error is not a *calibration.Error, it is wrapped as ErrCalibrationFailed.
func wrapCalibrationErr(err error) error {
	if err == nil {
		return nil
	}

	var ce *calibration.Error
	if !errors.As(err, &ce) {
		return WrapError(ErrCalibrationFailed, err.Error(), err)
	}

	switch ce.Code {
	case calibration.ErrCodeBetaOutOfRange:
		return ErrBetaOutOfRange()
	case calibration.ErrCodeTestQualityRange:
		return ErrTestQualityOutOfRange()
	case calibration.ErrCodeFinalQualityRange:
		return ErrFinalQualityOutOfRange()
	case calibration.ErrCodeStegoQualityRange:
		return ErrStegoQualityOutOfRange()
	case calibration.ErrCodeNoQualityFactors:
		return ErrNoQualityFactors()
	case calibration.ErrCodeEmptyHistograms:
		return ErrEmptyHistograms()
	case calibration.ErrCodeDecodeStegoImage:
		return ErrDecodeStegoImage(ce.Cause)
	case calibration.ErrCodeConvertToYCbCr:
		return ErrConvertToYCbCr(ce.Cause)
	case calibration.ErrCodeCropImage:
		return ErrCropImage(ce.Cause)
	case calibration.ErrCodeApplyBlur:
		return ErrApplyBlur(ce.Cause)
	case calibration.ErrCodeConvertToRGB:
		return ErrConvertToRGB(ce.Cause)
	case calibration.ErrCodeIntermediateCompress:
		return ErrIntermediateCompress(ce.Cause)
	case calibration.ErrCodeIntermediateDecode:
		return ErrIntermediateDecode(ce.Cause)
	case calibration.ErrCodeRecompress:
		return ErrRecompress(ce.Cause)
	case calibration.ErrCodeExtractCoverCoeffs:
		return ErrExtractCoverCoefficients(ce.Cause)
	default:
		return WrapError(ErrCalibrationFailed, ce.Message, ce.Cause)
	}
}

// histogramCalibratorWrapper wraps calibration.HistogramCalibrator and converts
// between root and calibration types.
type histogramCalibratorWrapper struct {
	inner calibration.HistogramCalibrator
}

// CalculateL2Distance delegates and converts types.
func (w *histogramCalibratorWrapper) CalculateL2Distance(
	stegoHist, coverHist DCTHistogram,
	beta float64,
) (float64, error) {
	distance, err := w.inner.CalculateL2Distance(
		calibration.DCTHistogram{Counts: stegoHist.Counts, Component: stegoHist.Component, FrequencyBand: stegoHist.FrequencyBand},
		calibration.DCTHistogram{Counts: coverHist.Counts, Component: coverHist.Component, FrequencyBand: coverHist.FrequencyBand},
		beta,
	)
	if err != nil {
		return 0, wrapCalibrationErr(err)
	}
	return distance, nil
}

// CalibrateWithMultipleQF delegates and converts types.
func (w *histogramCalibratorWrapper) CalibrateWithMultipleQF(
	stegoImage []byte,
	stegoQuality int,
	stegoHistograms []DCTHistogram,
	qualityFactors []int,
) (*CalibrationResult, error) {
	calResult, err := w.inner.CalibrateWithMultipleQF(
		stegoImage,
		stegoQuality,
		toCalibrationHistograms(stegoHistograms),
		qualityFactors,
	)
	if err != nil {
		return nil, wrapCalibrationErr(err)
	}
	return fromCalibrationResult(calResult), nil
}

// =============================================================================
// Calibration Dependency Adapters (root interfaces -> calibration-local interfaces)
// =============================================================================

// calibrationBetaEstimatorAdapter wraps a root BetaEstimator to satisfy
// the calibration package's betaEstimator interface. It converts root
// DCTHistogram types to calibration DCTHistogram types.
type calibrationBetaEstimatorAdapter struct {
	inner BetaEstimator
}

// EstimateBeta delegates to the inner estimator and converts types.
func (a *calibrationBetaEstimatorAdapter) EstimateBeta(
	stegoHistograms, coverHistograms []calibration.DCTHistogram,
) (*calibration.BetaEstimationResult, error) {
	result, err := a.inner.EstimateBeta(
		fromCalibrationHistograms(stegoHistograms),
		fromCalibrationHistograms(coverHistograms),
	)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	return &calibration.BetaEstimationResult{
		Beta:         result.Beta,
		PerModeBetas: result.PerModeBetas,
		Confidence:   result.Confidence,
		IsClean:      result.IsClean,
		MinBeta:      result.MinBeta,
		BetaCV:       result.BetaCV,
	}, nil
}

// EstimateBetaForMode delegates to the inner estimator and converts types.
func (a *calibrationBetaEstimatorAdapter) EstimateBetaForMode(
	stegoHist, coverHist calibration.DCTHistogram,
) (beta, confidence float64, err error) {
	return a.inner.EstimateBetaForMode(
		DCTHistogram{Counts: stegoHist.Counts, Component: stegoHist.Component, FrequencyBand: stegoHist.FrequencyBand},
		DCTHistogram{Counts: coverHist.Counts, Component: coverHist.Component, FrequencyBand: coverHist.FrequencyBand},
	)
}

// calibrationHistogramEstimatorAdapter wraps a root HistogramEstimator to satisfy
// the calibration package's histogramEstimator interface.
type calibrationHistogramEstimatorAdapter struct {
	inner HistogramEstimator
}

// EstimateCoverHistogram delegates and converts types.
//
//nolint:gocritic // tooManyResultsChecker: 6 returns required by algorithm interface contract
func (a *calibrationHistogramEstimatorAdapter) EstimateCoverHistogram(stegoImage []byte) (
	stegoHistograms []calibration.DCTHistogram,
	coverHistograms []calibration.DCTHistogram,
	quality int,
	coverTotalP int,
	coverTotalAbsH1 int,
	err error,
) {
	rootStego, rootCover, q, p, h1, err := a.inner.EstimateCoverHistogram(stegoImage)
	if err != nil {
		return nil, nil, 0, 0, 0, err
	}
	return toCalibrationHistograms(rootStego), toCalibrationHistograms(rootCover), q, p, h1, nil
}

// calibrationJPEGCodecAdapter wraps a root JPEGCodec to satisfy
// the calibration package's jpegCodec interface.
type calibrationJPEGCodecAdapter struct {
	inner JPEGCodec
}

// Decode implements the calibration jpegCodec adapter by forwarding to the
// wrapped root JPEGCodec.
func (a *calibrationJPEGCodecAdapter) Decode(data []byte) (pixels []byte, width, height int, err error) {
	return a.inner.Decode(data)
}

// Encode implements the calibration jpegCodec adapter by forwarding to the
// wrapped root JPEGCodec.
func (a *calibrationJPEGCodecAdapter) Encode(pixels []byte, width, height, quality int) (data []byte, err error) {
	return a.inner.Encode(pixels, width, height, quality)
}

// QualityFactor implements the calibration jpegCodec adapter by forwarding to
// the wrapped root JPEGCodec.
func (a *calibrationJPEGCodecAdapter) QualityFactor() int {
	return a.inner.QualityFactor()
}

// IsBaseline implements the calibration jpegCodec adapter by forwarding to the
// wrapped root JPEGCodec.
func (a *calibrationJPEGCodecAdapter) IsBaseline() bool {
	return a.inner.IsBaseline()
}

// QuantizationTables and EncodeWithTables forward the optional TableAwareCodec
// capability to the calibration package so its §4 final recompress can reuse
// the stego's real quantization table (Fridrich §3.2). When the wrapped codec
// is not table-aware they degrade to nil tables / scalar encode, which the
// calibration package detects and falls back from.
func (a *calibrationJPEGCodecAdapter) QuantizationTables() (luma, chroma []int) {
	if ta, ok := a.inner.(estimator.TableAwareCodec); ok {
		return ta.QuantizationTables()
	}
	return nil, nil
}

// EncodeWithTables implements the optional table-aware calibration jpegCodec
// path: it forwards to the wrapped codec's EncodeWithTables when it is
// table-aware, otherwise falls back to a scalar Encode at fallbackQuality.
func (a *calibrationJPEGCodecAdapter) EncodeWithTables(
	pixels []byte, width, height, fallbackQuality int,
	lumaTable, chromaTable []int,
) ([]byte, error) {
	if ta, ok := a.inner.(estimator.TableAwareCodec); ok {
		return ta.EncodeWithTables(pixels, width, height, fallbackQuality, lumaTable, chromaTable)
	}
	return a.inner.Encode(pixels, width, height, fallbackQuality)
}

// calibrationImageProcessorAdapter wraps a root ImageProcessor to satisfy
// the calibration package's imageProcessor interface.
type calibrationImageProcessorAdapter struct {
	inner ImageProcessor
}

// ConvertToYCbCr implements the calibration imageProcessor adapter by forwarding
// to the wrapped root ImageProcessor.
func (a *calibrationImageProcessorAdapter) ConvertToYCbCr(rgbPixels []byte, width, height int) ([]byte, error) {
	return a.inner.ConvertToYCbCr(rgbPixels, width, height)
}

// ConvertToRGB implements the calibration imageProcessor adapter by forwarding
// to the wrapped root ImageProcessor.
func (a *calibrationImageProcessorAdapter) ConvertToRGB(ycbcrPixels []byte, width, height int) ([]byte, error) {
	return a.inner.ConvertToRGB(ycbcrPixels, width, height)
}

// CropImage implements the calibration imageProcessor adapter by forwarding to
// the wrapped root ImageProcessor.
func (a *calibrationImageProcessorAdapter) CropImage(pixels []byte, width, height, channels, cropSize int) (cropped []byte, croppedWidth, croppedHeight int, err error) {
	return a.inner.CropImage(pixels, width, height, channels, cropSize)
}

// ApplyBlur implements the calibration imageProcessor adapter by forwarding to
// the wrapped root ImageProcessor.
func (a *calibrationImageProcessorAdapter) ApplyBlur(pixels []byte, width, height, channels int, epsilon float64) ([]byte, error) {
	return a.inner.ApplyBlur(pixels, width, height, channels, epsilon)
}

// calibrationCoeffExtractorAdapter wraps a root CoefficientExtractor to satisfy
// the calibration package's coefficientExtractor interface. It converts root
// DCTCoefficient types to calibration DCTCoefficient types.
type calibrationCoeffExtractorAdapter struct {
	inner CoefficientExtractor
}

// Extract implements the calibration coefficientExtractor adapter: it runs the
// wrapped root CoefficientExtractor and converts the root DCTCoefficient values
// to the calibration package's DCTCoefficient type.
func (a *calibrationCoeffExtractorAdapter) Extract(data []byte) ([]calibration.DCTCoefficient, error) {
	rootCoeffs, err := a.inner.Extract(data)
	if err != nil {
		return nil, err
	}
	calCoeffs := make([]calibration.DCTCoefficient, len(rootCoeffs))
	for i, c := range rootCoeffs {
		calCoeffs[i] = calibration.DCTCoefficient{
			Value:     c.Value,
			Row:       c.Row,
			Col:       c.Col,
			Component: c.Component,
		}
	}
	return calCoeffs, nil
}

// =============================================================================
// Calibration Factory Function
// =============================================================================

// NewHistogramCalibrator creates a new histogram calibrator.
//
// Parameters:
//   - jpegCodec: JPEG encoder/decoder (also provides quality detection)
//   - imageProc: Image processing operations
//   - coeffExtract: DCT coefficient extractor
//
// Returns:
//   - HistogramCalibrator: A new histogram calibrator instance wrapped to root types
func NewHistogramCalibrator(
	codecInst JPEGCodec,
	imageProc ImageProcessor,
	coeffExtract CoefficientExtractor,
) HistogramCalibrator {
	// Create root-level estimator wrappers for calibration dependencies
	betaEst := NewBetaEstimator()
	histEst := NewHistogramEstimator(codecInst, imageProc, coeffExtract)

	// Create calibration instance with adapted dependencies
	inner := calibration.NewHistogramCalibrator(
		&calibrationHistogramEstimatorAdapter{inner: histEst},
		&calibrationBetaEstimatorAdapter{inner: betaEst},
		&calibrationJPEGCodecAdapter{inner: codecInst},
		&calibrationImageProcessorAdapter{inner: imageProc},
		&calibrationCoeffExtractorAdapter{inner: coeffExtract},
	)

	return &histogramCalibratorWrapper{inner: inner}
}
