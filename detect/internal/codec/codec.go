// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package codec

import (
	"math"

	"github.com/0verkilll/jpeg"
)

// =============================================================================
// Codec-Local Types
// =============================================================================

// DCTCoefficient represents a single DCT coefficient with its position
// information in the 8x8 DCT block. This is a codec-local copy of the root
// steganalysis.DCTCoefficient type to avoid circular imports. The root package
// converts between this type and steganalysis.DCTCoefficient when wiring the
// facade.
type DCTCoefficient struct {
	Row       int
	Col       int
	Component int
	Value     int16
}

// =============================================================================
// JPEG Integration Interfaces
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

	// QuantizationTables returns the luminance and chrominance quantization
	// tables of the last decoded image. Each is a 64-entry slice in ZIGZAG
	// order (as stored in the JPEG DQT marker). Either may be nil if no image
	// has been decoded or the table is absent (e.g. chroma on a grayscale JPEG).
	//
	// Must be called after Decode(). These tables are intended to be passed to
	// EncodeWithTables so a re-compression reuses the source image's actual
	// quantization rather than a standard table scaled by an estimated scalar
	// quality (Fridrich §3.2 cover-histogram estimation).
	QuantizationTables() (luma, chroma []int)

	// EncodeWithTables compresses raw RGB pixel data to JPEG format using the
	// supplied quantization tables instead of deriving them from a scalar
	// quality factor.
	//
	// lumaTable and chromaTable are 64-entry slices in ZIGZAG order (the order
	// returned by QuantizationTables / the JPEG DQT marker). A nil table falls
	// back to the standard-scaled table at the given fallbackQuality for that
	// channel. fallbackQuality is also used for any encoder bookkeeping that
	// still needs a scalar.
	//
	// Chroma subsampling and all other encoder behavior match Encode().
	EncodeWithTables(
		pixels []byte, width, height, fallbackQuality int,
		lumaTable, chromaTable []int,
	) (data []byte, err error)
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
	ConvertToYCbCr(rgbPixels []byte, width, height int) (ycbcrPixels []byte, err error)

	// ConvertToRGB converts YCbCr pixels to RGB color space.
	ConvertToRGB(ycbcrPixels []byte, width, height int) (rgbPixels []byte, err error)

	// CropImage removes pixels from image edges.
	CropImage(pixels []byte, width, height, channels, cropSize int) (
		croppedPixels []byte, newWidth, newHeight int, err error,
	)

	// ApplyBlur applies a smoothing blur to reduce quantization noise.
	ApplyBlur(pixels []byte, width, height, channels int, epsilon float64) (
		blurredPixels []byte, err error,
	)
}

// =============================================================================
// Dimension Validation Constants
// =============================================================================

// MaxImageDimension is the maximum supported image dimension (width or height).
// This prevents integer overflow in width * height calculations.
const MaxImageDimension = 65535

// MaxPixelCount is the maximum total number of pixels (width * height) allowed.
// This prevents excessive memory allocation for images with extreme aspect ratios.
const MaxPixelCount = 100_000_000

// minQualityFactor is the minimum JPEG quality factor (standard range).
const minQualityFactor = 1

// maxQualityFactor is the maximum JPEG quality factor (standard range).
const maxQualityFactor = 100

// Image processing constants for blur clamping and rounding.
const (
	// maxByteValue is the maximum value for an 8-bit color channel (0-255).
	// Used to clamp blurred pixel values to the valid byte range.
	maxByteValue = 255

	// roundingOffset is added before truncating a float64 to a byte to
	// achieve rounding-to-nearest behavior (equivalent to math.Round for
	// non-negative values). For example, 127.6 + 0.5 = 128.1, which
	// truncates to 128.
	roundingOffset = 0.5
)

// =============================================================================
// Error Types
// =============================================================================

// Error represents an error from the codec package.
// It carries a code string for programmatic handling and a human-readable message.
type Error struct {
	Cause   error
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

// Unwrap returns the underlying cause, if any.
func (e *Error) Unwrap() error {
	return e.Cause
}

const (
	// ErrCodeDecodeFailed is the error code returned when JPEG decoding fails
	// due to invalid or corrupted image data.
	ErrCodeDecodeFailed = "decode_failed"

	// ErrCodeNotBaseline is the error code returned when the JPEG image is not
	// baseline encoded (SOF0), which is required for F5 steganalysis.
	ErrCodeNotBaseline = "not_baseline_jpeg"

	// ErrCodeInvalidDimensions is the error code returned when image width or
	// height is zero or negative.
	ErrCodeInvalidDimensions = "invalid_dimensions"

	// ErrCodeNilPixelData is the error code returned when nil pixel data is
	// passed to an encoding or processing operation.
	ErrCodeNilPixelData = "nil_pixel_data"

	// ErrCodeInvalidDimensionsChannels is the error code returned when image
	// dimensions or channel count are invalid (zero or negative).
	ErrCodeInvalidDimensionsChannels = "invalid_dimensions_or_channels"

	// ErrCodePixelLengthMismatch is the error code returned when the pixel
	// buffer length does not match the expected size for the given dimensions.
	ErrCodePixelLengthMismatch = "pixel_length_mismatch"

	// ErrCodeQualityOutOfRange is the error code returned when the JPEG
	// quality factor is outside the valid [1, 100] range.
	ErrCodeQualityOutOfRange = "quality_out_of_range"

	// ErrCodeEncoderQualityFailed is the error code returned when setting the
	// encoder quality factor fails.
	ErrCodeEncoderQualityFailed = "encoder_quality_failed"

	// ErrCodeEncodingFailed is the error code returned when JPEG encoding
	// fails after quality and dimension validation have passed.
	ErrCodeEncodingFailed = "encoding_failed"

	// ErrCodeNilRGBPixels is the error code returned when nil RGB pixel data
	// is passed to a color space conversion operation.
	ErrCodeNilRGBPixels = "nil_rgb_pixels"

	// ErrCodeNilYCbCrPixels is the error code returned when nil YCbCr pixel
	// data is passed to a color space conversion operation.
	ErrCodeNilYCbCrPixels = "nil_ycbcr_pixels"

	// ErrCodeNegativeCropSize is the error code returned when a negative crop
	// size is specified for image cropping.
	ErrCodeNegativeCropSize = "negative_crop_size"

	// ErrCodeCropTooLarge is the error code returned when the crop size would
	// remove all pixels from the image (cropSize >= width or height for the
	// top-left-only crop semantics; see CropImage doc).
	ErrCodeCropTooLarge = "crop_too_large"

	// ErrCodeCoeffExtraction is the error code returned when DCT coefficient
	// extraction from JPEG data fails.
	ErrCodeCoeffExtraction = "coeff_extraction"

	// ErrCodeNilEncoder is the error code returned when the JPEG encoder
	// instance is nil, indicating initialization failure.
	ErrCodeNilEncoder = "nil_encoder"

	// ErrCodeDimensionOverflow is the error code returned when dimension
	// calculations (width * height * channels) would cause integer overflow.
	ErrCodeDimensionOverflow = "dimension_overflow"

	// ErrCodeDimensionTooLarge is the error code returned when a single
	// dimension (width or height) exceeds MaxImageDimension.
	ErrCodeDimensionTooLarge = "dimension_too_large"

	// ErrCodeInvalidEpsilon is the error code returned when the blur epsilon
	// parameter is NaN, Inf, or outside the valid [0, 1] range.
	ErrCodeInvalidEpsilon = "invalid_epsilon"

	// ErrCodeInvalidChannels is the error code returned when the channel
	// count is zero or negative.
	ErrCodeInvalidChannels = "invalid_channels"

	// ErrCodePixelCountTooLarge is the error code returned when the total
	// pixel count (width * height) exceeds MaxPixelCount.
	ErrCodePixelCountTooLarge = "pixel_count_too_large"

	// ErrCodeInvalidQuantTable is the error code returned when an explicit
	// quantization table passed to EncodeWithTables does not have 64 entries.
	ErrCodeInvalidQuantTable = "invalid_quant_table"
)

// =============================================================================
// Integer Overflow Prevention
// =============================================================================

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

// CheckDimensionOverflow validates image dimensions and checks for integer overflow
// in the calculation width * height * channels.
func CheckDimensionOverflow(width, height, channels int) error {
	if width <= 0 || height <= 0 || channels <= 0 {
		return &Error{
			Code:    ErrCodeInvalidDimensionsChannels,
			Message: translate("error.invalid_dimensions_or_channels", "invalid dimensions or channels"),
		}
	}

	if width > MaxImageDimension {
		return &Error{
			Code:    ErrCodeDimensionTooLarge,
			Message: translate("error.width_exceeds_maximum", "width exceeds maximum"),
		}
	}
	if height > MaxImageDimension {
		return &Error{
			Code:    ErrCodeDimensionTooLarge,
			Message: translate("error.height_exceeds_maximum", "height exceeds maximum"),
		}
	}

	pixels, ok := safeMul(width, height)
	if !ok {
		return &Error{
			Code:    ErrCodeDimensionOverflow,
			Message: translate("error.dimension_overflow", "dimension overflow"),
		}
	}

	if pixels > MaxPixelCount {
		return &Error{
			Code:    ErrCodePixelCountTooLarge,
			Message: translate("error.pixel_count_exceeds_maximum", "pixel count exceeds maximum"),
		}
	}

	_, ok = safeMul(pixels, channels)
	if !ok {
		return &Error{
			Code:    ErrCodeDimensionOverflow,
			Message: translate("error.dimension_overflow", "dimension overflow"),
		}
	}

	return nil
}

// validateEpsilon validates the epsilon parameter for blur operations.
func validateEpsilon(epsilon float64) error {
	if math.IsNaN(epsilon) || math.IsInf(epsilon, 0) {
		return &Error{
			Code:    ErrCodeInvalidEpsilon,
			Message: translate("error.epsilon_nan_or_inf", "epsilon is NaN or Inf"),
		}
	}
	if epsilon < 0 || epsilon > 1 {
		return &Error{
			Code:    ErrCodeInvalidEpsilon,
			Message: translate("error.epsilon_out_of_range", "epsilon out of range [0, 1]"),
		}
	}
	return nil
}

// validateQuality validates the JPEG quality parameter.
func validateQuality(quality int) error {
	if quality < minQualityFactor || quality > maxQualityFactor {
		return &Error{
			Code:    ErrCodeQualityOutOfRange,
			Message: translate("error.quality_out_of_range", "quality out of range [1, 100]"),
		}
	}
	return nil
}

// validateCropSize validates crop size against image dimensions. CropImage
// shifts the origin by cropSize in both axes (top-left only), so the
// post-crop dimensions are (width-cropSize, height-cropSize). The crop is
// invalid when it would consume the entire row or column.
func validateCropSize(cropSize, width, height int) error {
	if cropSize < 0 {
		return &Error{
			Code:    ErrCodeNegativeCropSize,
			Message: translate("error.negative_crop_size", "negative crop size"),
		}
	}

	if cropSize >= width || cropSize >= height {
		return &Error{
			Code:    ErrCodeCropTooLarge,
			Message: translate("error.crop_too_large_for_dimensions", "crop size too large for image dimensions"),
		}
	}

	return nil
}

// =============================================================================
// JPEGCodec Adapter
// =============================================================================

// jpegCodecAdapter wraps the jpeg package's encoder and decoder to implement
// the JPEGCodec interface.
type jpegCodecAdapter struct {
	encoder        jpeg.Encoder
	decoder        *jpeg.Decoder
	coeffExtractor jpeg.CoefficientExtractor
}

// Decode decompresses JPEG data to raw RGB pixel values using full IDCT reconstruction.
func (a *jpegCodecAdapter) Decode(data []byte) (pixels []byte, width, height int, err error) {
	img, err := a.decoder.Decode(data)
	if err != nil {
		return nil, 0, 0, &Error{
			Code:    ErrCodeDecodeFailed,
			Message: translate("error.decode_failed", "JPEG decode failed"),
			Cause:   err,
		}
	}

	if !a.decoder.IsBaseline() {
		return nil, 0, 0, &Error{
			Code:    ErrCodeNotBaseline,
			Message: translate("error.not_baseline", "not a baseline JPEG"),
		}
	}

	bounds := img.Bounds()
	width = bounds.Dx()
	height = bounds.Dy()

	if width <= 0 || height <= 0 {
		return nil, 0, 0, &Error{
			Code:    ErrCodeInvalidDimensions,
			Message: translate("error.invalid_dimensions", "invalid image dimensions"),
		}
	}

	if err := CheckDimensionOverflow(width, height, 3); err != nil {
		return nil, 0, 0, err
	}

	pixels = make([]byte, width*height*3)

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			r, g, b, _ := img.At(x+bounds.Min.X, y+bounds.Min.Y).RGBA()
			idx := (y*width + x) * 3
			pixels[idx] = byte((r >> 8) & 0xFF)
			pixels[idx+1] = byte((g >> 8) & 0xFF)
			pixels[idx+2] = byte((b >> 8) & 0xFF)
		}
	}

	return pixels, width, height, nil
}

// QualityFactor returns the detected quality factor of the last decoded image.
func (a *jpegCodecAdapter) QualityFactor() int {
	return a.decoder.QualityFactor()
}

// IsBaseline returns whether the last decoded image was baseline JPEG.
func (a *jpegCodecAdapter) IsBaseline() bool {
	return a.decoder.IsBaseline()
}

// QuantizationTables returns the luminance (component 0) and chrominance
// (component 1) quantization tables of the last decoded image, each as a
// 64-entry slice in zigzag order. Either may be nil.
func (a *jpegCodecAdapter) QuantizationTables() (luma, chroma []int) {
	return a.decoder.QuantizationTable(0), a.decoder.QuantizationTable(1)
}

// encoderOptionsAccessor is implemented by the concrete baseline encoder and
// lets the adapter set explicit quantization tables without widening the public
// jpeg.Encoder interface.
type encoderOptionsAccessor interface {
	GetOptions() *jpeg.EncoderOptions
	SetOptions(*jpeg.EncoderOptions) error
}

// EncodeWithTables compresses RGB pixels using the supplied zigzag-order
// quantization tables. A nil table falls back to the standard table scaled by
// fallbackQuality for that channel.
func (a *jpegCodecAdapter) EncodeWithTables(
	pixels []byte, width, height, fallbackQuality int,
	lumaTable, chromaTable []int,
) ([]byte, error) {
	if a.encoder == nil {
		return nil, &Error{
			Code:    ErrCodeNilEncoder,
			Message: translate("error.nil_encoder", "encoder is nil"),
		}
	}

	accessor, ok := a.encoder.(encoderOptionsAccessor)
	if !ok {
		// Encoder doesn't support explicit tables; fall back to scalar quality.
		return a.Encode(pixels, width, height, fallbackQuality)
	}

	lumNatural, lumErr := zigzagSliceToNatural(lumaTable)
	if lumErr != nil {
		return nil, lumErr
	}
	chromNatural, chromErr := zigzagSliceToNatural(chromaTable)
	if chromErr != nil {
		return nil, chromErr
	}

	// Snapshot and temporarily override the encoder's quantization tables.
	opts := accessor.GetOptions()
	prevLum, prevChrom := opts.LuminanceQuantTable, opts.ChrominanceQuantTable
	opts.LuminanceQuantTable = lumNatural
	opts.ChrominanceQuantTable = chromNatural
	defer func() {
		opts.LuminanceQuantTable = prevLum
		opts.ChrominanceQuantTable = prevChrom
	}()

	return a.Encode(pixels, width, height, fallbackQuality)
}

// zigzagSliceToNatural converts a 64-entry zigzag-order table slice to a
// natural-order [64]int pointer suitable for EncoderOptions. A nil or
// wrong-length slice returns a nil pointer (caller falls back to scalar quality
// for that channel) without error, except a non-empty wrong length is reported.
func zigzagSliceToNatural(table []int) (*[jpeg.BlockSize2]int, error) {
	if table == nil {
		return nil, nil
	}
	if len(table) != jpeg.BlockSize2 {
		return nil, &Error{
			Code:    ErrCodeInvalidQuantTable,
			Message: translate("error.invalid_quant_table", "quantization table must have 64 entries"),
		}
	}
	var zz [jpeg.BlockSize2]int
	copy(zz[:], table)
	natural := jpeg.ZigzagToNatural(zz)
	return &natural, nil
}

// Encode compresses raw RGB pixel data to JPEG format.
func (a *jpegCodecAdapter) Encode(pixels []byte, width, height, quality int) ([]byte, error) {
	if a.encoder == nil {
		return nil, &Error{
			Code:    ErrCodeNilEncoder,
			Message: translate("error.nil_encoder", "encoder is nil"),
		}
	}

	if pixels == nil {
		return nil, &Error{
			Code:    ErrCodeNilPixelData,
			Message: translate("error.nil_pixel_data", "nil pixel data"),
		}
	}

	if width <= 0 || height <= 0 {
		return nil, &Error{
			Code:    ErrCodeInvalidDimensions,
			Message: translate("error.invalid_dimensions", "invalid image dimensions"),
		}
	}

	if dimErr := CheckDimensionOverflow(width, height, 3); dimErr != nil {
		return nil, dimErr
	}

	if qualErr := validateQuality(quality); qualErr != nil {
		return nil, qualErr
	}

	expectedLen := width * height * 3
	if len(pixels) != expectedLen {
		return nil, &Error{
			Code:    ErrCodePixelLengthMismatch,
			Message: translate("error.pixel_buffer_length_mismatch", "pixel buffer length mismatch"),
		}
	}

	imgData := &jpeg.ImageData{
		Width:         width,
		Height:        height,
		Pixels:        pixels,
		Stride:        width * 3,
		ColorSpace:    jpeg.ColorSpaceRGB,
		BitsPerSample: 8,
	}

	if qualityErr := a.encoder.SetQuality(quality); qualityErr != nil {
		return nil, &Error{
			Code:    ErrCodeEncoderQualityFailed,
			Message: translate("error.encoder_quality_failed", "failed to set encoder quality"),
			Cause:   qualityErr,
		}
	}

	data, err := a.encoder.Encode(imgData)
	if err != nil {
		return nil, &Error{
			Code:    ErrCodeEncodingFailed,
			Message: translate("error.encoding_failed", "JPEG encoding failed"),
			Cause:   err,
		}
	}

	return data, nil
}

// =============================================================================
// CoefficientExtractor Adapter
// =============================================================================

// coefficientExtractorAdapter wraps the jpeg package's coefficient extractor
// to implement the CoefficientExtractor interface.
type coefficientExtractorAdapter struct {
	decoder jpeg.CoefficientExtractor
}

// Extract retrieves all DCT coefficients from a JPEG file.
func (a *coefficientExtractorAdapter) Extract(data []byte) ([]DCTCoefficient, error) {
	jpegCoeffs, err := a.decoder.Extract(data)
	if err != nil {
		return nil, &Error{
			Code:    ErrCodeCoeffExtraction,
			Message: translate("error.coeff_extraction_failed", "coefficient extraction failed"),
			Cause:   err,
		}
	}

	coeffs := make([]DCTCoefficient, len(jpegCoeffs))
	for i, jc := range jpegCoeffs {
		coeffs[i] = DCTCoefficient{
			Value:     jc.Value,
			Row:       jc.Row,
			Col:       jc.Col,
			Component: jc.Component,
		}
	}

	return coeffs, nil
}

// =============================================================================
// ImageProcessor Adapter
// =============================================================================

// imageProcessorAdapter provides image manipulation operations by implementing
// the ImageProcessor interface.
type imageProcessorAdapter struct {
	colorConverter jpeg.ColorConverter
}

// ConvertToYCbCr converts RGB pixels to YCbCr color space.
func (a *imageProcessorAdapter) ConvertToYCbCr(rgbPixels []byte, width, height int) (ycbcrPixels []byte, err error) {
	if rgbPixels == nil {
		return nil, &Error{
			Code:    ErrCodeNilRGBPixels,
			Message: translate("error.nil_rgb_pixels", "nil RGB pixels"),
		}
	}

	if err := CheckDimensionOverflow(width, height, 3); err != nil {
		return nil, err
	}

	expectedLen := width * height * 3
	if len(rgbPixels) != expectedLen {
		return nil, &Error{
			Code:    ErrCodePixelLengthMismatch,
			Message: translate("error.pixel_buffer_length_mismatch", "pixel buffer length mismatch"),
		}
	}

	ycbcrPixels = make([]byte, len(rgbPixels))

	for i := 0; i < len(rgbPixels); i += 3 {
		r := rgbPixels[i]
		g := rgbPixels[i+1]
		b := rgbPixels[i+2]

		y, cb, cr := a.colorConverter.RGBToYCbCr(r, g, b)

		ycbcrPixels[i] = y
		ycbcrPixels[i+1] = cb
		ycbcrPixels[i+2] = cr
	}

	return ycbcrPixels, nil
}

// ConvertToRGB converts YCbCr pixels to RGB color space.
func (a *imageProcessorAdapter) ConvertToRGB(ycbcrPixels []byte, width, height int) (rgbPixels []byte, err error) {
	if ycbcrPixels == nil {
		return nil, &Error{
			Code:    ErrCodeNilYCbCrPixels,
			Message: translate("error.nil_ycbcr_pixels", "nil YCbCr pixels"),
		}
	}

	if err := CheckDimensionOverflow(width, height, 3); err != nil {
		return nil, err
	}

	expectedLen := width * height * 3
	if len(ycbcrPixels) != expectedLen {
		return nil, &Error{
			Code:    ErrCodePixelLengthMismatch,
			Message: translate("error.pixel_buffer_length_mismatch", "pixel buffer length mismatch"),
		}
	}

	rgbPixels = make([]byte, len(ycbcrPixels))

	for i := 0; i < len(ycbcrPixels); i += 3 {
		y := ycbcrPixels[i]
		cb := ycbcrPixels[i+1]
		cr := ycbcrPixels[i+2]

		r, g, b := a.colorConverter.YCbCrToRGB(y, cb, cr)

		rgbPixels[i] = r
		rgbPixels[i+1] = g
		rgbPixels[i+2] = b
	}

	return rgbPixels, nil
}

// CropImage shifts the image origin by cropSize pixels from the top-left and
// returns the trimmed pixel buffer. The new dimensions are
// (width-cropSize, height-cropSize); the right and bottom edges are kept.
//
// This implements the Fridrich/Goljan/Hogea (2002) §3.2 crop-by-4-pixels step
// used to break the alignment between the stego-image's 8×8 DCT grid and the
// recompression grid. Per the paper ("crop the image by 4 columns",
// abstract: "cropping it by four pixels in both directions"), the intent is a
// (cropSize, cropSize) origin shift — not symmetric trimming. A symmetric
// crop produces the same grid misalignment but loses 2× as many statistics,
// which materially degrades message-length recovery on small images and on
// stegos at full embedding capacity.
func (a *imageProcessorAdapter) CropImage(pixels []byte, width, height, channels, cropSize int) (
	croppedPixels []byte, newWidth, newHeight int, err error,
) {
	if pixels == nil {
		return nil, 0, 0, &Error{
			Code:    ErrCodeNilPixelData,
			Message: translate("error.nil_pixel_data", "nil pixel data"),
		}
	}

	if width <= 0 || height <= 0 {
		return nil, 0, 0, &Error{
			Code:    ErrCodeInvalidDimensionsChannels,
			Message: translate("error.invalid_dimensions", "invalid dimensions"),
		}
	}
	if channels <= 0 {
		return nil, 0, 0, &Error{
			Code:    ErrCodeInvalidChannels,
			Message: translate("error.invalid_channels", "invalid channels"),
		}
	}

	if err := validateCropSize(cropSize, width, height); err != nil {
		return nil, 0, 0, err
	}

	newWidth = width - cropSize
	newHeight = height - cropSize

	if err := CheckDimensionOverflow(width, height, channels); err != nil {
		return nil, 0, 0, err
	}

	if err := CheckDimensionOverflow(newWidth, newHeight, channels); err != nil {
		return nil, 0, 0, err
	}

	expectedInputLen := width * height * channels
	if len(pixels) != expectedInputLen {
		return nil, 0, 0, &Error{
			Code:    ErrCodePixelLengthMismatch,
			Message: translate("error.pixel_buffer_length_mismatch", "pixel buffer length mismatch"),
		}
	}

	croppedPixels = make([]byte, newWidth*newHeight*channels)

	for y := 0; y < newHeight; y++ {
		srcRow := y + cropSize
		for x := 0; x < newWidth; x++ {
			srcCol := x + cropSize

			srcIdx := (srcRow*width + srcCol) * channels
			dstIdx := (y*newWidth + x) * channels

			for c := 0; c < channels; c++ {
				croppedPixels[dstIdx+c] = pixels[srcIdx+c]
			}
		}
	}

	return croppedPixels, newWidth, newHeight, nil
}

// ApplyBlur applies a plus-shaped smoothing blur to reduce quantization noise.
//
// The kernel applies only to the 4 cardinal neighbors (up, down, left, right):
//
//	[  0    e    0  ]
//	[  e  1-4e   e  ]
//	[  0    e    0  ]
//
// At image boundaries, fewer than 4 neighbors are valid. The center weight
// is adjusted to 1 - validCount*epsilon so that weights always sum to 1.
func (a *imageProcessorAdapter) ApplyBlur(pixels []byte, width, height, channels int, epsilon float64) (
	blurredPixels []byte, err error,
) {
	if err := validateBlurInput(pixels, width, height, channels, epsilon); err != nil {
		return nil, err
	}

	blurredPixels = make([]byte, len(pixels))
	applyBlurKernel(pixels, blurredPixels, width, height, channels, epsilon)

	return blurredPixels, nil
}

// validateBlurInput validates all preconditions for the blur operation:
// non-nil pixels, positive dimensions and channels, valid epsilon, no
// overflow, and correct buffer length.
func validateBlurInput(pixels []byte, width, height, channels int, epsilon float64) error {
	if pixels == nil {
		return &Error{
			Code:    ErrCodeNilPixelData,
			Message: translate("error.nil_pixel_data", "nil pixel data"),
		}
	}

	if width <= 0 || height <= 0 {
		return &Error{
			Code:    ErrCodeInvalidDimensionsChannels,
			Message: translate("error.invalid_dimensions", "invalid dimensions"),
		}
	}
	if channels <= 0 {
		return &Error{
			Code:    ErrCodeInvalidChannels,
			Message: translate("error.invalid_channels", "invalid channels"),
		}
	}

	if err := validateEpsilon(epsilon); err != nil {
		return err
	}

	if err := CheckDimensionOverflow(width, height, channels); err != nil {
		return err
	}

	expectedLen := width * height * channels
	if len(pixels) != expectedLen {
		return &Error{
			Code:    ErrCodePixelLengthMismatch,
			Message: translate("error.pixel_buffer_length_mismatch", "pixel buffer length mismatch"),
		}
	}

	return nil
}

// applyBlurKernel iterates over every pixel channel and applies the
// plus-shaped smoothing kernel with the given epsilon weight. The caller
// must ensure src and dst have identical length and that all dimension
// checks have passed.
func applyBlurKernel(src, dst []byte, width, height, channels int, epsilon float64) {
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			for c := 0; c < channels; c++ {
				centerIdx := (y*width+x)*channels + c
				centerVal := float64(src[centerIdx])

				neighborSum, validCount := sumCardinalNeighbors(src, x, y, c, width, height, channels)

				centerWeight := 1.0 - float64(validCount)*epsilon
				blurredVal := centerWeight*centerVal + epsilon*neighborSum

				if blurredVal < 0 {
					blurredVal = 0
				} else if blurredVal > maxByteValue {
					blurredVal = maxByteValue
				}

				dst[centerIdx] = byte(blurredVal + roundingOffset)
			}
		}
	}
}

// sumCardinalNeighbors sums the pixel values of the four cardinal neighbors
// (up, down, left, right) at position (x, y) for channel c. It returns the
// sum and the number of valid (in-bounds) neighbors.
func sumCardinalNeighbors(pixels []byte, x, y, c, width, height, channels int) (neighborSum float64, validCount int) {
	if y > 0 {
		neighborSum += float64(pixels[((y-1)*width+x)*channels+c])
		validCount++
	}
	if y < height-1 {
		neighborSum += float64(pixels[((y+1)*width+x)*channels+c])
		validCount++
	}
	if x > 0 {
		neighborSum += float64(pixels[(y*width+(x-1))*channels+c])
		validCount++
	}
	if x < width-1 {
		neighborSum += float64(pixels[(y*width+(x+1))*channels+c])
		validCount++
	}

	return neighborSum, validCount
}

// =============================================================================
// Factory Functions
// =============================================================================

// NewJPEGCodec creates a new JPEGCodec adapter that wraps the jpeg package.
//
// The returned codec provides JPEG encoding and decoding operations suitable
// for the steganalysis pipeline. Decoding uses full IDCT reconstruction via
// the jpeg package's ImageDecoder for pixel-perfect image recovery.
func NewJPEGCodec() JPEGCodec {
	encoder, err := jpeg.NewEncoder(jpeg.FormatBaselineJPEG, jpeg.DefaultEncoderOptions())
	if err != nil {
		fallbackEncoder, fallbackErr := jpeg.NewEncoder(jpeg.FormatBaselineJPEG, nil)
		if fallbackErr == nil {
			encoder = fallbackEncoder
		}
	}
	return &jpegCodecAdapter{
		encoder:        encoder,
		decoder:        jpeg.NewDecoderWithOptions(nil),
		coeffExtractor: jpeg.NewDecoder(),
	}
}

// NewCoefficientExtractor creates a new CoefficientExtractor adapter that
// wraps the jpeg package's DCT coefficient extraction functionality.
func NewCoefficientExtractor() CoefficientExtractor {
	return &coefficientExtractorAdapter{
		decoder: jpeg.NewDecoder(),
	}
}

// NewImageProcessor creates a new ImageProcessor adapter that provides
// image manipulation operations using the jpeg package's color conversion.
func NewImageProcessor() ImageProcessor {
	return &imageProcessorAdapter{
		colorConverter: jpeg.NewBT601Converter(),
	}
}
