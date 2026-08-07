// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator

// =============================================================================
// Histogram Estimator Interface & Implementation
// =============================================================================
//
// This file implements the Fridrich et al. crop-and-recompress method
// for estimating cover-image DCT histograms from a suspected stego-image.
//
// The pipeline:
//  1. Decode stego-image to pixel domain
//  2. Crop edges (removes block boundary artifacts)
//  3. Apply slight blur (reduces quantization noise)
//  4. Recompress with same quality factor
//  5. Extract DCT coefficients from both original and recompressed
//  6. Build histograms for low-frequency modes (1,2), (2,1), and (2,2)
//
// Reference: J. Fridrich, M. Goljan, D. Hogea, "Steganalysis of JPEG Images:
// Breaking the F5 Algorithm," Information Hiding 2002, LNCS 2578, pp. 310-323,
// Springer-Verlag, 2002. §3.2 specifies the crop-by-4-pixels + 3x3 lowpass
// cover-histogram estimator implemented here.
// =============================================================================

// coeffHistogramCapacity is the number of distinct coefficient values in the analyzed
// range [CoeffRangeMin, CoeffRangeMax], used to pre-allocate histogram maps.
const coeffHistogramCapacity = CoeffRangeMax - CoeffRangeMin + 1

// HistogramEstimator estimates the cover-image DCT histogram from a suspected stego-image.
//
// Implementations must be safe for concurrent use.
type HistogramEstimator interface {
	// EstimateCoverHistogram implements the complete crop-and-recompress pipeline.
	//
	// The returned coverTotalP and coverTotalAbsH1 are the global non-zero
	// AC counts (P and h(1)) used by the message-length formula. They are
	// computed from the full uncropped stego image rather than the cropped
	// recompressed cover, because the crop area loss biases the message
	// length low by ~1.5–8% depending on image size. P_stego differs from
	// the true P_cover only by β·h_cover(1) which is centred and smaller.
	//nolint:gocritic // tooManyResultsChecker: 6 returns required by algorithm interface contract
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
// Local Codec Interfaces (avoids importing codec package)
// =============================================================================

// JPEGCodec provides JPEG encoding, decoding, and quality detection.
type JPEGCodec interface {
	Decode(data []byte) (pixels []byte, width, height int, err error)
	Encode(pixels []byte, width, height, quality int) (data []byte, err error)
	QualityFactor() int
	IsBaseline() bool
}

// TableAwareCodec is an OPTIONAL capability a JPEGCodec may implement to expose
// the last-decoded image's actual quantization tables and to re-compress using
// explicit tables.
//
// Fridrich/Goljan/Hogea (2002) §3.2 requires the cover-histogram estimate to be
// recompressed with the SAME quantization table as the stego image. The default
// path recompresses with a standard table scaled by a SCALAR estimated quality,
// which (a) is off-by-one for several quality factors and (b) never reproduces a
// non-standard source table — injecting a phantom β floor and a high
// false-positive rate on clean re-encoded covers. When the injected codec also
// implements TableAwareCodec, EstimateCoverHistogram reuses the stego's real
// tables instead, eliminating that bias.
//
// Codecs that do not implement this interface fall back to the scalar-quality
// Encode path unchanged.
type TableAwareCodec interface {
	// QuantizationTables returns the luminance and chrominance quantization
	// tables (each 64 entries, zigzag order) of the last decoded image. Either
	// may be nil. Must be called after Decode.
	QuantizationTables() (luma, chroma []int)

	// EncodeWithTables compresses pixels using the supplied zigzag-order
	// quantization tables; a nil table falls back to the standard table scaled
	// by fallbackQuality for that channel.
	EncodeWithTables(
		pixels []byte, width, height, fallbackQuality int,
		lumaTable, chromaTable []int,
	) (data []byte, err error)
}

// ImageProcessor provides image manipulation operations.
type ImageProcessor interface {
	ConvertToYCbCr(rgbPixels []byte, width, height int) ([]byte, error)
	ConvertToRGB(ycbcrPixels []byte, width, height int) ([]byte, error)
	CropImage(pixels []byte, width, height, channels, cropSize int) ([]byte, int, int, error)
	ApplyBlur(pixels []byte, width, height, channels int, epsilon float64) ([]byte, error)
}

// CoefficientExtractor extracts DCT coefficients from JPEG data.
type CoefficientExtractor interface {
	Extract(data []byte) ([]DCTCoefficient, error)
}

// =============================================================================
// Histogram Estimator Implementation
// =============================================================================

// histogramEstimatorImpl implements the HistogramEstimator interface.
type histogramEstimatorImpl struct {
	jpegCodec    JPEGCodec
	imageProc    ImageProcessor
	coeffExtract CoefficientExtractor
	// cropPixels is the number of pixels to remove from each edge before
	// re-compression. Zero disables cropping (preserves DCT block alignment).
	cropPixels int
	// blurEpsilon is the 3×3 lowpass filter strength applied after crop.
	// Zero disables blurring (no-op pass-through).
	blurEpsilon float64
}

// NewHistogramEstimator creates a new histogram estimator with the required
// dependencies using the standard Fridrich parameters (4-pixel crop,
// ε=0.01 blur).
//
// The parameters accept any types that satisfy the local codec interfaces.
// In practice, the root facade passes codec wrapper instances that implement
// these interfaces implicitly.
func NewHistogramEstimator(
	codec JPEGCodec,
	imgProc ImageProcessor,
	coeffExt CoefficientExtractor,
) HistogramEstimator {
	return &histogramEstimatorImpl{
		jpegCodec:    codec,
		imageProc:    imgProc,
		coeffExtract: coeffExt,
		cropPixels:   DefaultCropPixels,
		blurEpsilon:  DefaultBlurEpsilon,
	}
}

// NewHistogramEstimatorWithCrop creates a histogram estimator with configurable
// crop size and blur strength. Use cropPixels=0 to preserve DCT block
// alignment (no edge crop) and blurEpsilon=0 to skip blurring entirely.
//
// The standard Fridrich pipeline uses cropPixels=DefaultCropPixels (4) and
// blurEpsilon=DefaultBlurEpsilon (0.01). Passing crop=0, blur=0 is useful
// for retry-without-crop strategies on saturated-β images where the
// 4-pixel shift inflates h(1).
func NewHistogramEstimatorWithCrop(
	codec JPEGCodec,
	imgProc ImageProcessor,
	coeffExt CoefficientExtractor,
	cropPixels int,
	blurEpsilon float64,
) HistogramEstimator {
	return &histogramEstimatorImpl{
		jpegCodec:    codec,
		imageProc:    imgProc,
		coeffExtract: coeffExt,
		cropPixels:   cropPixels,
		blurEpsilon:  blurEpsilon,
	}
}

// EstimateCoverHistogram implements the complete crop-and-recompress pipeline.
//
//nolint:gocritic // tooManyResultsChecker: 6 returns required by algorithm interface contract
func (h *histogramEstimatorImpl) EstimateCoverHistogram(stegoImage []byte) (
	stegoHistograms []DCTHistogram,
	coverHistograms []DCTHistogram,
	quality int,
	coverTotalP int,
	coverTotalAbsH1 int,
	err error,
) {
	// Step 1: Extract coefficients from original stego-image
	stegoCoeffs, err := h.coeffExtract.Extract(stegoImage)
	if err != nil {
		return nil, nil, 0, 0, 0, &PipelineError{Step: "extract_stego_coefficients", Cause: err}
	}

	// Step 2: Decode stego-image to pixel domain
	pixels, width, height, err := h.jpegCodec.Decode(stegoImage)
	if err != nil {
		return nil, nil, 0, 0, 0, &PipelineError{Step: "decode_stego_image", Cause: err}
	}

	// Step 3: Get JPEG quality factor from decoder (detected during Decode).
	// Still reported as the scalar `quality`, but the recompress below prefers
	// the stego's ACTUAL quantization tables when the codec exposes them.
	quality = h.jpegCodec.QualityFactor()

	// Capture the stego's real quantization tables (zigzag order) immediately
	// after Decode, while QuantizationTables reflects this image. These are used
	// in Step 7 to satisfy Fridrich §3.2 (recompress with the same table).
	var stegoLumaTable, stegoChromaTable []int
	tableAware, codecIsTableAware := h.jpegCodec.(TableAwareCodec)
	if codecIsTableAware {
		stegoLumaTable, stegoChromaTable = tableAware.QuantizationTables()
	}

	// Step 4: Crop h.cropPixels from all edges (0 = no crop, preserves block alignment)
	yCbCrPixels, err := h.imageProc.ConvertToYCbCr(pixels, width, height)
	if err != nil {
		return nil, nil, 0, 0, 0, &PipelineError{Step: "convert_to_ycbcr", Cause: err}
	}

	var croppedPixels []byte
	var croppedWidth, croppedHeight int
	if h.cropPixels > 0 {
		croppedPixels, croppedWidth, croppedHeight, err = h.imageProc.CropImage(
			yCbCrPixels, width, height, 3, h.cropPixels,
		)
		if err != nil {
			return nil, nil, 0, 0, 0, &PipelineError{Step: "crop_image", Cause: err}
		}
	} else {
		// crop=0: use the full image as the "cropped" output.
		croppedPixels = yCbCrPixels
		croppedWidth = width
		croppedHeight = height
	}

	// Step 5: Apply blur with h.blurEpsilon (0 = skip blur)
	var blurredPixels []byte
	if h.blurEpsilon > 0 {
		blurredPixels, err = h.imageProc.ApplyBlur(
			croppedPixels, croppedWidth, croppedHeight, 3, h.blurEpsilon,
		)
		if err != nil {
			return nil, nil, 0, 0, 0, &PipelineError{Step: "apply_blur", Cause: err}
		}
	} else {
		blurredPixels = croppedPixels
	}

	// Step 6: Convert back to RGB for JPEG encoding
	rgbPixels, err := h.imageProc.ConvertToRGB(blurredPixels, croppedWidth, croppedHeight)
	if err != nil {
		return nil, nil, 0, 0, 0, &PipelineError{Step: "convert_to_rgb", Cause: err}
	}

	// Step 7: Recompress the cover estimate.
	//
	// Fridrich §3.2 requires recompressing with the SAME quantization table as
	// the stego. When the codec exposes the stego's actual tables, use them
	// (table-matched recompression). Otherwise fall back to the legacy scalar
	// quality path (standard table scaled by the estimated Q), which is the only
	// option for mock/limited codecs and reproduces the old behavior exactly.
	var recompressedJPEG []byte
	if codecIsTableAware && stegoLumaTable != nil {
		recompressedJPEG, err = tableAware.EncodeWithTables(
			rgbPixels, croppedWidth, croppedHeight, quality, stegoLumaTable, stegoChromaTable,
		)
	} else {
		recompressedJPEG, err = h.jpegCodec.Encode(rgbPixels, croppedWidth, croppedHeight, quality)
	}
	if err != nil {
		return nil, nil, 0, 0, 0, &PipelineError{Step: "recompress", Cause: err}
	}

	// Step 8: Extract coefficients from recompressed image (cover estimate)
	coverCoeffs, err := h.coeffExtract.Extract(recompressedJPEG)
	if err != nil {
		return nil, nil, 0, 0, 0, &PipelineError{Step: "extract_cover_coefficients", Cause: err}
	}

	// Step 8b: Count global non-zero AC coefficients from the FULL stego
	// image, not the cropped+recompressed cover estimate.
	//
	// The cover histogram needed for Fridrich Eq.(3) β-estimation is
	// per-mode (low-frequency bins of three modes), so it's robust to the
	// 4-pixel crop the paper specifies. The TOTAL coefficient counts
	// fed into the message-length formula M = W(k)·β·(P-h(1)) are not:
	// dropping 4 pixels off two sides shrinks the image area by ~1.5%
	// on a 1024² and up to ~8% on a 100² thumbnail, biasing P low by
	// the same fraction and the reported message length with it.
	//
	// Counting against the un-cropped stego image eliminates that bias.
	// P_stego differs from the true P_cover only by β·h_cover(1) — for
	// β=0.1 with h(1)/P ≈ 0.3, that's ~3% the other direction — much
	// smaller than the crop loss, and centred (no systematic sign).
	coverTotalP, coverTotalAbsH1 = CountNonZeroACCoefficients(stegoCoeffs)

	// Step 9: Build histograms from both coefficient sets
	stegoHistograms = BuildHistograms(stegoCoeffs, width, height)
	coverHistograms = BuildHistograms(coverCoeffs, croppedWidth, croppedHeight)

	return stegoHistograms, coverHistograms, quality, coverTotalP, coverTotalAbsH1, nil
}

// CountNonZeroACCoefficients counts all non-zero AC coefficients across ALL
// JPEG components (Y, Cb, Cr) in raw coefficient data. This provides the
// global P (total non-zero) and global h(1) (total |value|=1) counts needed
// for message length estimation.
//
// # Why all channels (not just luminance)
//
// The Fridrich/Goljan/Hogea (2002) paper formulated its experiments on
// grayscale images, so the paper's text reads as if AC counts come from a
// single-channel histogram. But the REAL-world F5 implementations
// (F5.jar, the Android PixelKnot port) embed across all three channels —
// the embedder walks every non-zero AC coefficient regardless of
// component. Liu/Yang/Wang/Shi (2020) Eq. (1) likewise defines L over
// h_DCT, the total DCT count for the image, not per-channel.
//
// Pre-2026 versions of this function only counted Y. That under-counted
// P by ~3× on typical 4:2:0 color JPEGs and made Liu Eq. (8) k-inference
// incorrectly diverge from F5's actual k choice on color stego artifacts.
// The fix here aligns the global capacity count with what F5 actually used
// at embed time. Per-mode histograms used by Eq. (3) β estimation remain
// luminance-only (BuildModeHistogram, BuildHistograms) — those follow the
// paper's literal formulation and don't share this concern.
func CountNonZeroACCoefficients(coeffs []DCTCoefficient) (totalNonZero, totalAbsH1 int) {
	for _, c := range coeffs {
		// Skip DC coefficient at position (0,0). DC is never embedded by F5.
		if c.Row == 0 && c.Col == 0 {
			continue
		}
		if c.Value != 0 {
			totalNonZero++
			if c.Value == 1 || c.Value == -1 {
				totalAbsH1++
			}
		}
	}
	return totalNonZero, totalAbsH1
}

// BuildModeHistogram creates a DCT histogram for a specific frequency mode (row, col).
func BuildModeHistogram(coeffs []DCTCoefficient, row, col int) DCTHistogram {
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

// BuildHistograms creates per-frequency-mode DCT histograms from coefficient data.
// Returns three histograms for the Fridrich paper's low-frequency modes
// (1,2), (2,1), (2,2). The paper uses 1-indexed (k,l) notation where (1,1) is
// the DC coefficient, so these correspond to 0-indexed array positions
// (0,1), (1,0), (1,1) — the three lowest AC frequencies in the 8x8 DCT block.
func BuildHistograms(coeffs []DCTCoefficient, _, _ int) []DCTHistogram {
	histograms := make([]DCTHistogram, 0, NumLowFrequencyModes)
	histograms = append(histograms,
		BuildModeHistogram(coeffs, 0, 1),
		BuildModeHistogram(coeffs, 1, 0),
		BuildModeHistogram(coeffs, 1, 1),
	)
	return histograms
}

// =============================================================================
// Pipeline Error
// =============================================================================

// PipelineError represents an error from a specific step in the estimation pipeline.
type PipelineError struct {
	Cause error
	Step  string
}

// Error implements the error interface.
func (e *PipelineError) Error() string {
	if e.Cause != nil {
		return translateWithArgs("pipeline.error_at_step_with_cause",
			"estimator pipeline error at %s: %s", e.Step, e.Cause.Error())
	}
	return translateWithArgs("pipeline.error_at_step",
		"estimator pipeline error at %s", e.Step)
}

// Unwrap returns the underlying cause.
func (e *PipelineError) Unwrap() error {
	return e.Cause
}
