// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package calibration

// =============================================================================
// Calibration-Local Types
// =============================================================================
//
// These types mirror the root steganalysis package types. The root package
// converts between these types and steganalysis types when wiring the facade.
// This avoids circular imports between root and calibration.
// =============================================================================

// DCTHistogram represents a histogram of DCT coefficient values for a specific
// frequency band and color component. This is a calibration-local copy of the
// root steganalysis.DCTHistogram type to avoid circular imports.
type DCTHistogram struct {
	Counts        map[int]int
	Component     int
	FrequencyBand int
}

// DCTCoefficient represents a single DCT coefficient with its position
// information in the 8x8 DCT block. This is a calibration-local copy of the
// root steganalysis.DCTCoefficient type to avoid circular imports.
type DCTCoefficient struct {
	Row       int
	Col       int
	Component int
	Value     int16
}

// BetaEstimationResult contains the results of beta (modification rate)
// estimation, including per-mode breakdown and variance statistics. This is a
// calibration-local copy of the root type to avoid circular imports.
type BetaEstimationResult struct {
	PerModeBetas map[string]float64
	Beta         float64
	Confidence   float64
	MinBeta      float64
	BetaCV       float64
	IsClean      bool
}

// Result contains the results of multi-quality-factor calibration, including
// the best quality factor, calibrated beta, and double compression detection.
// This is a calibration-local copy of the root type to avoid circular imports.
type Result struct {
	QualityDistances   map[int]float64
	BestQuality        int
	CalibratedBeta     float64
	UncalibratedBeta   float64
	Confidence         float64
	IsDoubleCompressed bool
}

// =============================================================================
// Algorithm Constants
// =============================================================================

const (
	// MinQualityFactor is the minimum JPEG quality factor (standard range).
	MinQualityFactor = 1

	// MaxQualityFactor is the maximum JPEG quality factor (standard range).
	MaxQualityFactor = 100

	// DefaultCropPixels is the number of pixels to crop from each edge.
	DefaultCropPixels = 4

	// DefaultBlurEpsilon is the blur strength for the 3x3 low-pass filter.
	DefaultBlurEpsilon = 0.01

	// DoubleCompressionThreshold is the quality-factor gap (between the recovered
	// best primary quality and the stego quality) that flags double compression.
	// Lowered from 5 to 3 after a confirmed double-compressed F5 stego whose best
	// primary quality differed by 4 was missed; a saturated calibrated β is now
	// gated separately downstream so the lower threshold cannot cause a false
	// detection.
	DoubleCompressionThreshold = 3

	// CoeffRangeMin is the minimum DCT coefficient value analyzed in histograms.
	CoeffRangeMin = -5

	// CoeffRangeMax is the maximum DCT coefficient value analyzed in histograms.
	CoeffRangeMax = 5

	// NumLowFrequencyModes is the number of DCT frequency modes used in analysis.
	NumLowFrequencyModes = 3

	// FrequencyBandMode12 is the frequency band index for the Fridrich paper's
	// mode (1,2): first horizontal AC. Paper uses 1-indexed (k,l) where
	// (1,1)=DC, so 0-indexed array position is (0,1) and band = 0*8+1 = 1.
	FrequencyBandMode12 = 1

	// FrequencyBandMode21 is the frequency band index for the Fridrich paper's
	// mode (2,1): first vertical AC. 0-indexed (1,0); band = 1*8+0 = 8.
	FrequencyBandMode21 = 8

	// FrequencyBandMode22 is the frequency band index for the Fridrich paper's
	// mode (2,2): first diagonal AC. 0-indexed (1,1); band = 1*8+1 = 9.
	FrequencyBandMode22 = 9
)

// coeffHistogramCapacity is the number of distinct coefficient values in the analyzed
// range [CoeffRangeMin, CoeffRangeMax], used to pre-allocate histogram maps.
const coeffHistogramCapacity = CoeffRangeMax - CoeffRangeMin + 1

// Calibration computation constants control sentinel values and scaling factors
// used in the multi-quality-factor calibration pipeline.
const (
	// initialMaxDistance is the initial sentinel value for L2 distance comparison.
	// Set to a very large number so that any real distance will be smaller,
	// ensuring the first computed distance always becomes the new minimum.
	initialMaxDistance = 1e100

	// defaultCalibrationConfidence is the fallback confidence value used when
	// there are too few quality factor distances to compute meaningful
	// separation-based confidence (i.e., when only 0 or 1 distances are available).
	defaultCalibrationConfidence = 0.5

	// minDistanceFloor is the minimum value used for distance values in the
	// confidence ratio calculation. This prevents division by zero or
	// artificially inflated ratios when a distance is very close to zero.
	minDistanceFloor = 1.0

	// confidenceRatioScaleDivisor scales the sum of distance ratios
	// (ratio-to-second-best + ratio-to-average) into the [0, 1] confidence range.
	// The value 10.0 was empirically chosen so that a clear separation
	// (second-best distance ~5x the best) maps to confidence ~1.0.
	confidenceRatioScaleDivisor = 10.0

	// doubleCompressionImprovementFactor is the fraction of the single-
	// compression (uncalibrated) L2 distance a candidate PRIMARY quality must
	// beat before we accept the double-compression hypothesis for it. A
	// candidate wins only when its fit residual is < factor × single-comp
	// residual — i.e. it must explain the observed histogram MEANINGFULLY
	// better, not by a hair.
	//
	// Without this margin (the pre-2026-06 behavior) the sweep seeded its
	// running minimum at +∞, so the FIRST candidate quality always displaced
	// the single-compression baseline even on a clean, genuinely single-
	// compressed image — then detectDoubleCompression flipped true on any
	// ≥5 quality gap and the root adopted a phantom calibrated β. That was the
	// dominant false-positive source when WithQualityFactors was enabled
	// (measured ~70% FP on clean covers). Requiring a real improvement margin
	// makes single-compression the default and double-compression the
	// exception it actually is.
	doubleCompressionImprovementFactor = 0.85
)

// =============================================================================
// Error Types
// =============================================================================

// Error represents an error from the calibration package.
// It carries a code string for programmatic handling and a human-readable message.
type Error struct {
	Cause   error
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Cause != nil {
		// heap escape accepted: string concatenation is unavoidable for error formatting
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

// Unwrap returns the underlying cause, if any.
func (e *Error) Unwrap() error {
	return e.Cause
}

const (
	// ErrCodeBetaOutOfRange is the error code returned when a beta value falls
	// outside the valid [0, 1] range during L2 distance calculation.
	ErrCodeBetaOutOfRange = "beta_out_of_range"

	// ErrCodeTestQualityRange is the error code returned when the test quality
	// factor is outside the valid [1, 100] range in the calibration pipeline.
	ErrCodeTestQualityRange = "test_quality_out_of_range"

	// ErrCodeFinalQualityRange is the error code returned when the final
	// quality factor is outside the valid [1, 100] range in the calibration
	// pipeline.
	ErrCodeFinalQualityRange = "final_quality_out_of_range"

	// ErrCodeStegoQualityRange is the error code returned when the stego
	// quality factor is outside the valid [1, 100] range in multi-QF
	// calibration.
	ErrCodeStegoQualityRange = "stego_quality_out_of_range"

	// ErrCodeNoQualityFactors is the error code returned when no quality
	// factors are provided for multi-QF calibration.
	ErrCodeNoQualityFactors = "no_quality_factors"

	// ErrCodeEmptyHistograms is the error code returned when histogram input
	// contains no data for calibration.
	ErrCodeEmptyHistograms = "empty_histograms"

	// ErrCodeDecodeStegoImage is the error code returned when the stego image
	// cannot be decoded during the calibration pipeline.
	ErrCodeDecodeStegoImage = "decode_stego_image"

	// ErrCodeConvertToYCbCr is the error code returned when RGB to YCbCr
	// color space conversion fails during the calibration pipeline.
	ErrCodeConvertToYCbCr = "convert_to_ycbcr"

	// ErrCodeCropImage is the error code returned when image cropping fails
	// during the calibration pipeline.
	ErrCodeCropImage = "crop_image"

	// ErrCodeApplyBlur is the error code returned when blur application fails
	// during the calibration pipeline.
	ErrCodeApplyBlur = "apply_blur"

	// ErrCodeConvertToRGB is the error code returned when YCbCr to RGB
	// color space conversion fails during the calibration pipeline.
	ErrCodeConvertToRGB = "convert_to_rgb"

	// ErrCodeIntermediateCompress is the error code returned when intermediate
	// JPEG compression fails during the double compression calibration step.
	ErrCodeIntermediateCompress = "intermediate_compress"

	// ErrCodeIntermediateDecode is the error code returned when decoding the
	// intermediate JPEG fails during the double compression calibration step.
	ErrCodeIntermediateDecode = "intermediate_decode"

	// ErrCodeRecompress is the error code returned when final JPEG
	// recompression fails during the calibration pipeline.
	ErrCodeRecompress = "recompress"

	// ErrCodeExtractCoverCoeffs is the error code returned when DCT
	// coefficient extraction from the recompressed image fails during the
	// calibration pipeline.
	ErrCodeExtractCoverCoeffs = "extract_cover_coefficients"
)

// =============================================================================
// HistogramCalibrator Interface
// =============================================================================

// HistogramCalibrator implements double compression detection and calibration.
//
// JPEG images that have been compressed multiple times exhibit characteristic
// histogram artifacts. This interface detects double compression and adjusts
// the beta estimation accordingly by testing multiple quality factors.
//
// Implementations must be safe for concurrent use.
type HistogramCalibrator interface {
	// CalculateL2Distance computes the L2 distance between observed stego histogram
	// and expected histogram based on cover estimate and modification rate.
	CalculateL2Distance(stegoHist, coverHist DCTHistogram, beta float64) (float64, error)

	// EstimateHistogramWithQF estimates cover histogram using a specific quality factor.
	EstimateHistogramWithQF(stegoImage []byte, testQuality, finalQuality int) ([]DCTHistogram, error)

	// CalibrateWithMultipleQF tests multiple quality factors to find the best beta estimate.
	CalibrateWithMultipleQF(
		stegoImage []byte,
		stegoQuality int,
		stegoHistograms []DCTHistogram,
		qualityFactors []int,
	) (*Result, error)
}

// =============================================================================
// Local Codec Interfaces (avoids importing codec package)
// =============================================================================

// jpegCodec provides JPEG encoding, decoding, and quality detection.
type jpegCodec interface {
	Decode(data []byte) (pixels []byte, width, height int, err error)
	Encode(pixels []byte, width, height, quality int) (data []byte, err error)
	QualityFactor() int
	IsBaseline() bool
}

// tableAwareCodec is the OPTIONAL capability (mirrors estimator.TableAwareCodec)
// a jpegCodec may implement to expose the last-decoded image's actual
// quantization tables and recompress with explicit tables. The §4 calibration
// pipeline uses it so the FINAL recompress of the double-compression simulation
// is quantized with the stego's REAL table (Fridrich §3.2), while the
// intermediate compression sweeps a scalar candidate PRIMARY quality. Codecs
// that do not implement it fall back to the scalar-quality Encode path.
type tableAwareCodec interface {
	QuantizationTables() (luma, chroma []int)
	EncodeWithTables(
		pixels []byte, width, height, fallbackQuality int,
		lumaTable, chromaTable []int,
	) (data []byte, err error)
}

// imageProcessor provides image manipulation operations.
type imageProcessor interface {
	ConvertToYCbCr(rgbPixels []byte, width, height int) ([]byte, error)
	ConvertToRGB(ycbcrPixels []byte, width, height int) ([]byte, error)
	CropImage(pixels []byte, width, height, channels, cropSize int) ([]byte, int, int, error)
	ApplyBlur(pixels []byte, width, height, channels int, epsilon float64) ([]byte, error)
}

// coefficientExtractor extracts DCT coefficients from JPEG data.
type coefficientExtractor interface {
	Extract(data []byte) ([]DCTCoefficient, error)
}

// =============================================================================
// Local Estimator Interfaces (avoids importing estimator package)
// =============================================================================

// betaEstimator estimates the modification rate (beta).
type betaEstimator interface {
	EstimateBeta(stegoHistograms, coverHistograms []DCTHistogram) (*BetaEstimationResult, error)
	EstimateBetaForMode(stegoHist, coverHist DCTHistogram) (beta, confidence float64, err error)
}

// histogramEstimator estimates cover-image DCT histograms.
type histogramEstimator interface {
	EstimateCoverHistogram(stegoImage []byte) (
		stegoHistograms []DCTHistogram,
		coverHistograms []DCTHistogram,
		quality int,
		coverTotalP int,
		coverTotalAbsH1 int,
		err error,
	)
}

// =============================================================================
// Histogram Calibrator Implementation
// =============================================================================

// histogramCalibratorImpl implements the HistogramCalibrator interface.
// It detects double compression and calibrates beta estimation.
type histogramCalibratorImpl struct {
	histogramEstimator histogramEstimator
	betaEstimator      betaEstimator
	jpegCodec          jpegCodec
	imageProc          imageProcessor
	coeffExtract       coefficientExtractor
}

// NewHistogramCalibrator creates a new histogram calibrator.
//
// Parameters:
//   - histEst: Histogram estimator for cover histogram estimation
//   - betaEst: Beta estimator for modification rate calculation
//   - codec: JPEG encoder/decoder
//   - imgProc: Image processing operations
//   - coeffExt: DCT coefficient extractor
//
// Returns:
//   - HistogramCalibrator: A new histogram calibrator instance
func NewHistogramCalibrator(
	histEst histogramEstimator,
	betaEst betaEstimator,
	codec jpegCodec,
	imgProc imageProcessor,
	coeffExt coefficientExtractor,
) HistogramCalibrator {
	return &histogramCalibratorImpl{
		histogramEstimator: histEst,
		betaEstimator:      betaEst,
		jpegCodec:          codec,
		imageProc:          imgProc,
		coeffExtract:       coeffExt,
	}
}

// CalculateL2Distance computes L2 distance between stego and expected histograms.
//
// Formula from paper (Section 4), using absolute-value folded histograms:
//
//	E^(i)_kl = sum_{j>=0} [(H(j) - expected(j))^2]
//
// Where:
//   - For j=0: expected = h(0) + beta * h(1)
//   - For j>0: expected = (1-beta) * h(j) + beta * h(j+1)
//   - H(j) = foldedCount(stego, j), h(j) = foldedCount(cover, j)
//
// This measures how well the estimated cover histogram with modification rate beta
// matches the observed stego histogram.
func (c *histogramCalibratorImpl) CalculateL2Distance(
	stegoHist, coverHist DCTHistogram,
	beta float64,
) (float64, error) {
	// Validate beta range
	if beta < 0.0 || beta > 1.0 {
		return 0, &Error{
			Code:    ErrCodeBetaOutOfRange,
			Message: translate("error.beta_out_of_range", "beta value out of range (must be 0-1)"),
		}
	}

	// Find the maximum absolute coefficient value across both histograms
	maxD := maxAbsHistogramValue(stegoHist, coverHist)

	var distance float64

	// Calculate squared error for each absolute coefficient distance j from 0 to maxD
	for j := 0; j <= maxD; j++ {
		stegoJ := float64(foldedCount(stegoHist, j))

		var expected float64
		if j == 0 {
			// Special case for j=0:
			// expected H(0) = h(0) + beta*h(1)
			coverJ := float64(foldedCount(coverHist, 0))
			cover1 := float64(foldedCount(coverHist, 1))
			expected = coverJ + beta*cover1
		} else {
			// General case for j > 0:
			// expected H(j) = (1-beta)*h(j) + beta*h(j+1)
			coverJ := float64(foldedCount(coverHist, j))
			coverJPlus1 := float64(foldedCount(coverHist, j+1))
			expected = (1.0-beta)*coverJ + beta*coverJPlus1
		}

		// Add squared error
		errorVal := stegoJ - expected
		distance += errorVal * errorVal
	}

	return distance, nil
}

// EstimateHistogramWithQF estimates cover histogram using specific quality factor.
//
// This implements the double compression calibration step from Section 4:
// decode -> crop -> blur -> compress(testQuality) -> decompress -> recompress(finalQuality) -> extract
//
// The intermediate compression with testQuality (Q_i) simulates the double
// compression effect.
func (c *histogramCalibratorImpl) EstimateHistogramWithQF(
	stegoImage []byte,
	testQuality, finalQuality int,
) ([]DCTHistogram, error) {
	if err := validateQualityFactors(testQuality, finalQuality); err != nil {
		return nil, err
	}

	pre, err := c.decodeAndPreprocess(stegoImage)
	if err != nil {
		return nil, err
	}

	finalJPEG, intW, intH, err := c.doubleCompress(
		pre.rgbPixels, pre.croppedW, pre.croppedH, testQuality, finalQuality, pre.lumaTable, pre.chromaTable,
	)
	if err != nil {
		return nil, err
	}

	return c.extractCoverHistograms(finalJPEG, intW, intH)
}

// validateQualityFactors checks that test and final quality factors are within
// the valid JPEG quality range [1, 100].
func validateQualityFactors(testQuality, finalQuality int) error {
	if testQuality < MinQualityFactor || testQuality > MaxQualityFactor {
		return &Error{
			Code:    ErrCodeTestQualityRange,
			Message: translate("error.test_quality_out_of_range", "test quality out of range (must be 1-100)"),
		}
	}
	if finalQuality < MinQualityFactor || finalQuality > MaxQualityFactor {
		return &Error{
			Code:    ErrCodeFinalQualityRange,
			Message: translate("error.final_quality_out_of_range", "final quality out of range (must be 1-100)"),
		}
	}
	return nil
}

// preprocessedImage groups the outputs of the front half of the calibration
// pipeline (decodeAndPreprocess). It carries the cropped+blurred RGB pixels,
// their dimensions, and the stego's captured quantization tables that the §4
// final recompress must reuse.
type preprocessedImage struct {
	rgbPixels   []byte
	lumaTable   []int
	chromaTable []int
	croppedW    int
	croppedH    int
}

// decodeAndPreprocess decodes a stego JPEG image, converts to YCbCr, crops
// edges, applies blur, and converts back to RGB. This is the front half of the
// calibration pipeline (steps 1-5).
func (c *histogramCalibratorImpl) decodeAndPreprocess(stegoImage []byte) (preprocessedImage, error) {
	var (
		lumaTable   []int
		chromaTable []int
	)

	pixels, width, height, err := c.jpegCodec.Decode(stegoImage)
	if err != nil {
		return preprocessedImage{}, &Error{
			Code:    ErrCodeDecodeStegoImage,
			Message: translate("pipeline.decode_stego_image_failed", "failed to decode stego image"),
			Cause:   err,
		}
	}

	// Capture the stego's ACTUAL quantization tables immediately after the
	// stego decode — before any intermediate decode in doubleCompress would
	// overwrite the codec's cached tables. The §4 final recompress must use
	// these (Fridrich §3.2). Codecs that aren't table-aware leave them nil.
	if ta, ok := c.jpegCodec.(tableAwareCodec); ok {
		lumaTable, chromaTable = ta.QuantizationTables()
	}

	yCbCrPixels, err := c.imageProc.ConvertToYCbCr(pixels, width, height)
	if err != nil {
		return preprocessedImage{}, &Error{
			Code:    ErrCodeConvertToYCbCr,
			Message: translate("pipeline.convert_to_ycbcr_failed", "failed to convert to YCbCr"),
			Cause:   err,
		}
	}

	croppedPixels, croppedW, croppedH, err := c.imageProc.CropImage(
		yCbCrPixels, width, height, 3, DefaultCropPixels,
	)
	if err != nil {
		return preprocessedImage{}, &Error{
			Code:    ErrCodeCropImage,
			Message: translate("pipeline.crop_image_failed", "failed to crop image"),
			Cause:   err,
		}
	}

	blurredPixels, err := c.imageProc.ApplyBlur(
		croppedPixels, croppedW, croppedH, 3, DefaultBlurEpsilon,
	)
	if err != nil {
		return preprocessedImage{}, &Error{
			Code:    ErrCodeApplyBlur,
			Message: translate("pipeline.apply_blur_failed", "failed to apply blur"),
			Cause:   err,
		}
	}

	rgbPixels, err := c.imageProc.ConvertToRGB(blurredPixels, croppedW, croppedH)
	if err != nil {
		return preprocessedImage{}, &Error{
			Code:    ErrCodeConvertToRGB,
			Message: translate("pipeline.convert_to_rgb_failed", "failed to convert to RGB"),
			Cause:   err,
		}
	}

	return preprocessedImage{
		rgbPixels:   rgbPixels,
		croppedW:    croppedW,
		croppedH:    croppedH,
		lumaTable:   lumaTable,
		chromaTable: chromaTable,
	}, nil
}

// doubleCompress simulates double JPEG compression by encoding at testQuality
// (the candidate PRIMARY quality, scalar standard table — the prior history we
// are searching for), decoding, then re-encoding at finalQuality with the
// stego's ACTUAL quantization table when available (Fridrich §3.2). Passing a
// nil lumaTable falls back to the scalar finalQuality standard-table encode,
// preserving the legacy behavior for non-table-aware codecs.
func (c *histogramCalibratorImpl) doubleCompress(
	rgbPixels []byte, width, height, testQuality, finalQuality int,
	lumaTable, chromaTable []int,
) (finalJPEG []byte, intW, intH int, err error) {
	intermediateJPEG, err := c.jpegCodec.Encode(rgbPixels, width, height, testQuality)
	if err != nil {
		return nil, 0, 0, &Error{
			Code:    ErrCodeIntermediateCompress,
			Message: translate("pipeline.intermediate_compress_failed", "failed to compress with test quality"),
			Cause:   err,
		}
	}

	intermediatePixels, intW, intH, err := c.jpegCodec.Decode(intermediateJPEG)
	if err != nil {
		return nil, 0, 0, &Error{
			Code:    ErrCodeIntermediateDecode,
			Message: translate("pipeline.intermediate_decode_failed", "failed to decode intermediate JPEG"),
			Cause:   err,
		}
	}

	ta, tableAware := c.jpegCodec.(tableAwareCodec)
	if tableAware && lumaTable != nil {
		finalJPEG, err = ta.EncodeWithTables(
			intermediatePixels, intW, intH, finalQuality, lumaTable, chromaTable,
		)
	} else {
		finalJPEG, err = c.jpegCodec.Encode(intermediatePixels, intW, intH, finalQuality)
	}
	if err != nil {
		return nil, 0, 0, &Error{
			Code:    ErrCodeRecompress,
			Message: translate("pipeline.recompress_failed", "failed to recompress image"),
			Cause:   err,
		}
	}

	return finalJPEG, intW, intH, nil
}

// extractCoverHistograms extracts DCT coefficients from recompressed JPEG data
// and builds per-frequency-mode histograms (pipeline steps 9-10).
func (c *histogramCalibratorImpl) extractCoverHistograms(
	jpegData []byte, width, height int,
) ([]DCTHistogram, error) {
	coverCoeffs, err := c.coeffExtract.Extract(jpegData)
	if err != nil {
		return nil, &Error{
			Code:    ErrCodeExtractCoverCoeffs,
			Message: translate("pipeline.extract_cover_coefficients_failed", "failed to extract cover coefficients"),
			Cause:   err,
		}
	}

	coverHistograms := buildHistograms(coverCoeffs, width, height)
	return coverHistograms, nil
}

// CalibrateWithMultipleQF tests multiple quality factors and returns the best beta estimate.
//
// This implements the multi-QF calibration from Section 4:
//  1. For each quality factor Q_i in qualityFactors:
//     a. Estimate cover histogram with Q_i calibration
//     b. Calculate beta_i using least-squares
//     c. Calculate L2 distance E^(i) between stego and expected
//  2. Select beta where Q_i minimizes sum of L2 distances
func (c *histogramCalibratorImpl) CalibrateWithMultipleQF(
	stegoImage []byte,
	stegoQuality int,
	stegoHistograms []DCTHistogram,
	qualityFactors []int,
) (*Result, error) {
	if err := validateCalibrationInput(stegoQuality, stegoHistograms, qualityFactors); err != nil {
		return nil, err
	}

	uncalibratedCover, uncalibratedResult, err := c.calculateUncalibratedBeta(stegoImage, stegoHistograms)
	if err != nil {
		return nil, err
	}

	// Single-compression baseline: how well does the "no prior JPEG
	// compression" hypothesis (the uncalibrated cover estimate at its own β)
	// explain the observed stego histogram? This is the residual every
	// double-compression candidate must beat by a margin — without it the
	// sweep would always pick some primary Q even for a single-compressed
	// image. The baseline is recorded in QualityDistances under stegoQuality.
	uncalibratedDistance := c.averageL2Distance(stegoHistograms, uncalibratedCover, uncalibratedResult.Beta)

	bestQuality, bestBeta, qualityDistances := c.findBestQualityFactor(
		stegoImage, stegoQuality, stegoHistograms, qualityFactors,
		uncalibratedResult.Beta, uncalibratedDistance,
	)

	return assembleCalibrationResult(
		bestQuality, bestBeta, uncalibratedResult.Beta,
		stegoQuality, qualityDistances,
	), nil
}

// averageL2Distance returns the mean per-mode L2 distance between the observed
// stego histograms and the expected histograms predicted by the given cover
// estimate and modification rate. Modes whose distance cannot be computed are
// skipped. Returns +∞ when no mode could be evaluated so it never spuriously
// wins the min-distance comparison.
func (c *histogramCalibratorImpl) averageL2Distance(
	stegoHistograms, coverHistograms []DCTHistogram, beta float64,
) float64 {
	// beta fed to CalculateL2Distance must be in [0,1]; clamp defensively so a
	// saturated uncalibrated β still yields a usable (large) baseline residual
	// rather than an error that would drop the baseline entirely.
	b := beta
	if b < 0 {
		b = 0
	}
	if b > 1 {
		b = 1
	}
	total := 0.0
	modesUsed := 0
	for i, stegoHist := range stegoHistograms {
		if i >= len(coverHistograms) {
			break
		}
		d, err := c.CalculateL2Distance(stegoHist, coverHistograms[i], b)
		if err != nil {
			continue
		}
		total += d
		modesUsed++
	}
	if modesUsed == 0 {
		return initialMaxDistance
	}
	return total / float64(modesUsed)
}

// validateCalibrationInput validates the inputs for multi-QF calibration.
func validateCalibrationInput(stegoQuality int, stegoHistograms []DCTHistogram, qualityFactors []int) error {
	if len(qualityFactors) == 0 {
		return &Error{
			Code:    ErrCodeNoQualityFactors,
			Message: translate("error.no_quality_factors", "no quality factors provided for calibration"),
		}
	}
	if len(stegoHistograms) == 0 {
		return &Error{
			Code:    ErrCodeEmptyHistograms,
			Message: translate("error.empty_histograms", "histogram contains no data"),
		}
	}
	if stegoQuality < MinQualityFactor || stegoQuality > MaxQualityFactor {
		return &Error{
			Code:    ErrCodeStegoQualityRange,
			Message: translate("error.stego_quality_out_of_range", "stego quality out of range (must be 1-100)"),
		}
	}
	return nil
}

// calculateUncalibratedBeta estimates beta under the single-compression
// assumption, before any quality factor calibration. It also returns the
// uncalibrated cover histograms so the caller can compute the single-
// compression L2 baseline that the double-compression candidates must beat.
func (c *histogramCalibratorImpl) calculateUncalibratedBeta(
	stegoImage []byte, stegoHistograms []DCTHistogram,
) ([]DCTHistogram, *BetaEstimationResult, error) {
	_, uncalibratedCover, _, _, _, err := c.histogramEstimator.EstimateCoverHistogram(stegoImage)
	if err != nil {
		return nil, nil, err
	}

	result, err := c.betaEstimator.EstimateBeta(stegoHistograms, uncalibratedCover)
	if err != nil {
		return nil, nil, err
	}
	return uncalibratedCover, result, nil
}

// findBestQualityFactor tests each candidate PRIMARY quality factor and returns
// the best double-compression hypothesis ONLY if it explains the observed
// histogram meaningfully better than the single-compression baseline.
//
// The running minimum is seeded with the single-compression (uncalibrated)
// residual, and a candidate must beat it by doubleCompressionImprovementFactor
// to win. If none does, the single-compression baseline stands (bestQuality ==
// stegoQuality, bestBeta == the uncalibrated β), so a clean single-compressed
// image is never spuriously "calibrated". The single-compression baseline is
// recorded in qualityDistances under stegoQuality for transparency.
func (c *histogramCalibratorImpl) findBestQualityFactor(
	stegoImage []byte,
	stegoQuality int,
	stegoHistograms []DCTHistogram,
	qualityFactors []int,
	uncalibratedBeta, uncalibratedDistance float64,
) (bestQuality int, bestBeta float64, qualityDistances map[int]float64) {
	bestQuality = stegoQuality
	bestBeta = uncalibratedBeta
	qualityDistances = make(map[int]float64, len(qualityFactors)+1)
	qualityDistances[stegoQuality] = uncalibratedDistance

	// The bar to clear: a candidate must beat the single-compression residual
	// by the improvement margin. Track the best winning candidate distance so
	// successive candidates must keep improving.
	winThreshold := uncalibratedDistance * doubleCompressionImprovementFactor
	bestWinningDistance := initialMaxDistance

	for _, testQ := range qualityFactors {
		// The single-compression case is the seeded baseline; a candidate equal
		// to the stego quality carries no double-compression information.
		if testQ == stegoQuality {
			continue
		}

		distance, beta, ok := c.calibrateAtQualityFactor(stegoImage, testQ, stegoQuality, stegoHistograms)
		if !ok {
			continue
		}

		// Don't overwrite the seeded single-compression baseline if a candidate
		// happens to collide with stegoQuality in the map (skipped above), but
		// record every evaluated candidate's distance for transparency.
		qualityDistances[testQ] = distance

		// Accept this candidate only if it beats BOTH the single-compression
		// margin and any previously-accepted candidate.
		if distance < winThreshold && distance < bestWinningDistance {
			bestWinningDistance = distance
			bestQuality = testQ
			bestBeta = beta
		}
	}

	return bestQuality, bestBeta, qualityDistances
}

// calibrateAtQualityFactor estimates cover histograms at a single quality
// factor and returns the average L2 distance and beta. Returns ok=false if
// estimation or beta calculation fails for this quality factor.
func (c *histogramCalibratorImpl) calibrateAtQualityFactor(
	stegoImage []byte, testQ, stegoQuality int, stegoHistograms []DCTHistogram,
) (distance, beta float64, ok bool) {
	calibratedCover, err := c.EstimateHistogramWithQF(stegoImage, testQ, stegoQuality)
	if err != nil {
		return 0, 0, false
	}

	betaResult, err := c.betaEstimator.EstimateBeta(stegoHistograms, calibratedCover)
	if err != nil {
		return 0, 0, false
	}

	totalDistance := 0.0
	modesUsed := 0

	for i, stegoHist := range stegoHistograms {
		if i >= len(calibratedCover) {
			break
		}

		d, err := c.CalculateL2Distance(stegoHist, calibratedCover[i], betaResult.Beta)
		if err != nil {
			continue
		}

		totalDistance += d
		modesUsed++
	}

	if modesUsed > 0 {
		totalDistance /= float64(modesUsed)
	}

	return totalDistance, betaResult.Beta, true
}

// assembleCalibrationResult builds the final Result from the best quality
// factor selection, determining double compression and confidence.
func assembleCalibrationResult(
	bestQuality int,
	bestBeta, uncalibratedBeta float64,
	stegoQuality int,
	qualityDistances map[int]float64,
) *Result {
	isDoubleCompressed := detectDoubleCompression(bestQuality, stegoQuality)
	confidence := calculateCalibrationConfidence(qualityDistances, bestQuality)

	return &Result{
		BestQuality:        bestQuality,
		CalibratedBeta:     bestBeta,
		UncalibratedBeta:   uncalibratedBeta,
		QualityDistances:   qualityDistances,
		IsDoubleCompressed: isDoubleCompressed,
		Confidence:         confidence,
	}
}

// detectDoubleCompression returns true if the best quality factor differs from
// the stego quality by at least DoubleCompressionThreshold.
func detectDoubleCompression(bestQuality, stegoQuality int) bool {
	if bestQuality == stegoQuality {
		return false
	}
	qualityDiff := bestQuality - stegoQuality
	if qualityDiff < 0 {
		qualityDiff = -qualityDiff
	}
	return qualityDiff >= DoubleCompressionThreshold
}

// =============================================================================
// Helper Functions
// =============================================================================

// foldedCount returns the absolute-value folded histogram count for distance d.
// For d == 0, it returns counts[0] (the zero-coefficient count).
// For d > 0, it returns counts[d] + counts[-d], folding positive and negative
// coefficients at the same distance from zero.
func foldedCount(hist DCTHistogram, d int) int {
	if d == 0 {
		return hist.Counts[0]
	}
	return hist.Counts[d] + hist.Counts[-d]
}

// maxAbsHistogramValue finds the maximum absolute coefficient value across all histograms.
func maxAbsHistogramValue(histograms ...DCTHistogram) int {
	maxD := 0
	for _, hist := range histograms {
		for val := range hist.Counts {
			absVal := val
			if absVal < 0 {
				absVal = -absVal
			}
			if absVal > maxD {
				maxD = absVal
			}
		}
	}
	return maxD
}

// findHistogramRange finds the min and max coefficient values present in histograms.
func findHistogramRange(histograms ...DCTHistogram) (minVal, maxVal int) {
	minVal = 0
	maxVal = 0
	first := true

	for _, hist := range histograms {
		for val := range hist.Counts {
			if first {
				minVal = val
				maxVal = val
				first = false
			} else {
				if val < minVal {
					minVal = val
				}
				if val > maxVal {
					maxVal = val
				}
			}
		}
	}

	return minVal, maxVal
}

// calculateCalibrationConfidence calculates confidence based on distance separation.
func calculateCalibrationConfidence(distances map[int]float64, bestQ int) float64 {
	if len(distances) <= 1 {
		return defaultCalibrationConfidence
	}

	bestDistance := distances[bestQ]
	secondBest := initialMaxDistance
	var totalDistance float64
	count := 0

	for q, dist := range distances {
		if q == bestQ {
			continue
		}

		totalDistance += dist
		count++

		if dist < secondBest {
			secondBest = dist
		}
	}

	if count == 0 {
		return defaultCalibrationConfidence
	}

	avgDistance := totalDistance / float64(count)

	if bestDistance < minDistanceFloor {
		bestDistance = minDistanceFloor
	}
	if secondBest < minDistanceFloor {
		secondBest = minDistanceFloor
	}

	ratioToSecond := secondBest / bestDistance
	ratioToAvg := avgDistance / bestDistance

	confidence := clampConfidence((ratioToSecond + ratioToAvg) / confidenceRatioScaleDivisor)

	return confidence
}

// clampConfidence constrains a confidence value to [0.0, 1.0].
func clampConfidence(confidence float64) float64 {
	if confidence < 0.0 {
		return 0.0
	}
	if confidence > 1.0 {
		return 1.0
	}
	return confidence
}

// =============================================================================
// Histogram Building (local copies from estimator)
// =============================================================================

// buildModeHistogram creates a DCT histogram for a specific frequency mode (row, col).
func buildModeHistogram(coeffs []DCTCoefficient, row, col int) DCTHistogram {
	hist := DCTHistogram{
		Counts:        make(map[int]int, coeffHistogramCapacity),
		Component:     0,
		FrequencyBand: row*8 + col,
	}

	for _, coeff := range coeffs {
		if coeff.Row != row || coeff.Col != col {
			continue
		}
		if coeff.Component != 0 {
			continue
		}
		val := int(coeff.Value)
		if val >= CoeffRangeMin && val <= CoeffRangeMax {
			hist.Counts[val]++
		}
	}

	return hist
}

// buildHistograms creates per-frequency-mode DCT histograms from coefficient data.
// Returns three histograms for the Fridrich paper's low-frequency modes
// (1,2), (2,1), (2,2). Paper notation is 1-indexed with (1,1)=DC, which maps to
// 0-indexed array positions (0,1), (1,0), (1,1) — the lowest AC frequencies.
func buildHistograms(coeffs []DCTCoefficient, _, _ int) []DCTHistogram {
	histograms := make([]DCTHistogram, 0, NumLowFrequencyModes)
	histograms = append(histograms,
		buildModeHistogram(coeffs, 0, 1),
		buildModeHistogram(coeffs, 1, 0),
		buildModeHistogram(coeffs, 1, 1),
	)
	return histograms
}
