// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package codec_test

import (
	"errors"
	"math"
	"testing"

	"github.com/0verkilll/f5/detect/internal/codec"
)

// =============================================================================
// Tests: Error Type
// =============================================================================

func TestError_Message(t *testing.T) {
	t.Parallel()

	err := &codec.Error{
		Code:    codec.ErrCodeDecodeFailed,
		Message: "decode failed",
	}

	if err.Error() != "decode failed" {
		t.Errorf("expected %q, got %q", "decode failed", err.Error())
	}
}

func TestError_MessageWithCause(t *testing.T) {
	t.Parallel()

	cause := errors.New("underlying problem")
	err := &codec.Error{
		Code:    codec.ErrCodeDecodeFailed,
		Message: "decode failed",
		Cause:   cause,
	}

	expected := "decode failed: underlying problem"
	if err.Error() != expected {
		t.Errorf("expected %q, got %q", expected, err.Error())
	}
}

func TestError_Unwrap(t *testing.T) {
	t.Parallel()

	cause := errors.New("root cause")
	err := &codec.Error{
		Code:    codec.ErrCodeDecodeFailed,
		Message: "decode failed",
		Cause:   cause,
	}

	unwrapped := err.Unwrap()
	if !errors.Is(err, cause) {
		t.Errorf("Unwrap() returned %v, expected %v", unwrapped, cause)
	}
}

func TestError_UnwrapNil(t *testing.T) {
	t.Parallel()

	err := &codec.Error{
		Code:    codec.ErrCodeDecodeFailed,
		Message: "decode failed",
	}

	if err.Unwrap() != nil {
		t.Error("Unwrap() should return nil when no cause")
	}
}

func TestError_Codes(t *testing.T) {
	t.Parallel()

	codes := []string{
		codec.ErrCodeDecodeFailed,
		codec.ErrCodeNotBaseline,
		codec.ErrCodeInvalidDimensions,
		codec.ErrCodeNilPixelData,
		codec.ErrCodeInvalidDimensionsChannels,
		codec.ErrCodePixelLengthMismatch,
		codec.ErrCodeQualityOutOfRange,
		codec.ErrCodeEncoderQualityFailed,
		codec.ErrCodeEncodingFailed,
		codec.ErrCodeNilRGBPixels,
		codec.ErrCodeNilYCbCrPixels,
		codec.ErrCodeNegativeCropSize,
		codec.ErrCodeCropTooLarge,
		codec.ErrCodeCoeffExtraction,
		codec.ErrCodeNilEncoder,
		codec.ErrCodeDimensionOverflow,
		codec.ErrCodeDimensionTooLarge,
		codec.ErrCodeInvalidEpsilon,
		codec.ErrCodeInvalidChannels,
		codec.ErrCodePixelCountTooLarge,
	}

	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		if code == "" {
			t.Error("found empty error code")
		}
		if seen[code] {
			t.Errorf("duplicate error code: %s", code)
		}
		seen[code] = true
	}
}

// =============================================================================
// Tests: Factory Functions
// =============================================================================

func TestNewJPEGCodec_ReturnsNonNil(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	if c == nil {
		t.Fatal("NewJPEGCodec() returned nil")
	}
}

func TestNewCoefficientExtractor_ReturnsNonNil(t *testing.T) {
	t.Parallel()

	ce := codec.NewCoefficientExtractor()
	if ce == nil {
		t.Fatal("NewCoefficientExtractor() returned nil")
	}
}

func TestNewImageProcessor_ReturnsNonNil(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	if proc == nil {
		t.Fatal("NewImageProcessor() returned nil")
	}
}

// =============================================================================
// Tests: CheckDimensionOverflow
// =============================================================================

func TestCheckDimensionOverflow_Valid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		w, h, ch int
	}{
		{"small", 8, 8, 3},
		{"medium", 640, 480, 3},
		{"hd", 1920, 1080, 3},
		{"single_channel", 100, 100, 1},
		{"four_channels", 100, 100, 4},
		{"min_dimension", 1, 1, 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := codec.CheckDimensionOverflow(tc.w, tc.h, tc.ch)
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestCheckDimensionOverflow_Invalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		w, h, ch int
	}{
		{"zero_width", 0, 100, 3},
		{"zero_height", 100, 0, 3},
		{"zero_channels", 100, 100, 0},
		{"negative_width", -1, 100, 3},
		{"negative_height", 100, -1, 3},
		{"negative_channels", 100, 100, -1},
		{"width_too_large", 65536, 100, 3},
		{"height_too_large", 100, 65536, 3},
		{"pixel_count_too_large", 65535, 65535, 3},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := codec.CheckDimensionOverflow(tc.w, tc.h, tc.ch)
			if err == nil {
				t.Error("expected error for invalid dimensions")
			}
		})
	}
}

func TestCheckDimensionOverflow_ErrorCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		expectedCode string
		w            int
		h            int
		ch           int
	}{
		{"zero_width", codec.ErrCodeInvalidDimensionsChannels, 0, 100, 3},
		{"negative_height", codec.ErrCodeInvalidDimensionsChannels, 100, -1, 3},
		{"negative_channels", codec.ErrCodeInvalidDimensionsChannels, 100, 100, -1},
		{"width_exceeds_max", codec.ErrCodeDimensionTooLarge, 65536, 100, 3},
		{"height_exceeds_max", codec.ErrCodeDimensionTooLarge, 100, 65536, 3},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := codec.CheckDimensionOverflow(tc.w, tc.h, tc.ch)
			if err == nil {
				t.Fatal("expected error")
			}
			var codecErr *codec.Error
			if errors.As(err, &codecErr) {
				if codecErr.Code != tc.expectedCode {
					t.Errorf("expected code %q, got %q", tc.expectedCode, codecErr.Code)
				}
			} else {
				t.Errorf("expected *codec.Error, got %T", err)
			}
		})
	}
}

// =============================================================================
// Tests: Encode
// =============================================================================

func TestEncode_NilPixels(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	_, err := c.Encode(nil, 8, 8, 75)
	if err == nil {
		t.Fatal("expected error for nil pixels")
	}

	var codecErr *codec.Error
	if errors.As(err, &codecErr) {
		if codecErr.Code != codec.ErrCodeNilPixelData {
			t.Errorf("expected code %q, got %q", codec.ErrCodeNilPixelData, codecErr.Code)
		}
	}
}

func TestEncode_InvalidDimensions(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	pixels := make([]byte, 192)

	tests := []struct {
		name string
		w, h int
	}{
		{"zero_width", 0, 8},
		{"zero_height", 8, 0},
		{"negative_width", -1, 8},
		{"negative_height", 8, -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := c.Encode(pixels, tc.w, tc.h, 75)
			if err == nil {
				t.Error("expected error for invalid dimensions")
			}
		})
	}
}

func TestEncode_InvalidQuality(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	pixels := make([]byte, 8*8*3)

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
			_, err := c.Encode(pixels, 8, 8, tc.quality)
			if err == nil {
				t.Error("expected error for invalid quality")
			}
		})
	}
}

func TestEncode_PixelLengthMismatch(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()

	tests := []struct {
		name     string
		pixelLen int
		w, h     int
	}{
		{"too_short", 10, 8, 8},
		{"too_long", 300, 8, 8},
		{"off_by_one_short", 8*8*3 - 1, 8, 8},
		{"off_by_one_long", 8*8*3 + 1, 8, 8},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pixels := make([]byte, tc.pixelLen)
			_, err := c.Encode(pixels, tc.w, tc.h, 75)
			if err == nil {
				t.Error("expected error for pixel length mismatch")
			}
		})
	}
}

func TestEncode_ValidSmallImage(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	pixels := make([]byte, 8*8*3)

	// Fill with a simple pattern
	for i := 0; i < len(pixels); i += 3 {
		pixels[i] = 128   // R
		pixels[i+1] = 128 // G
		pixels[i+2] = 128 // B
	}

	data, err := c.Encode(pixels, 8, 8, 75)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	if len(data) == 0 {
		t.Error("Encode returned empty data")
	}

	// Verify JPEG SOI marker
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		t.Error("output does not start with JPEG SOI marker")
	}
}

func TestEncode_QualityRange(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	pixels := make([]byte, 8*8*3)
	for i := range pixels {
		pixels[i] = 128
	}

	qualities := []int{1, 25, 50, 75, 100}
	for _, q := range qualities {
		data, err := c.Encode(pixels, 8, 8, q)
		if err != nil {
			t.Errorf("Encode with quality %d failed: %v", q, err)
		}
		if len(data) == 0 {
			t.Errorf("Encode with quality %d returned empty data", q)
		}
	}
}

// =============================================================================
// Tests: Decode
// =============================================================================

func TestDecode_NilInput(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	_, _, _, err := c.Decode(nil)
	if err == nil {
		t.Fatal("expected error for nil input")
	}
}

func TestDecode_EmptyInput(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	_, _, _, err := c.Decode([]byte{})
	if err == nil {
		t.Fatal("expected error for empty input")
	}
}

func TestDecode_InvalidJPEG(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	_, _, _, err := c.Decode([]byte{0x00, 0x01, 0x02, 0x03})
	if err == nil {
		t.Fatal("expected error for invalid JPEG data")
	}
}

func TestDecode_TruncatedJPEG(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	// Start with SOI marker but truncate
	_, _, _, err := c.Decode([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	if err == nil {
		t.Fatal("expected error for truncated JPEG")
	}
}

func TestEncodeDecode_Roundtrip(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	width, height := 16, 16
	pixels := make([]byte, width*height*3)

	// Fill with gradient pattern
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			idx := (y*width + x) * 3
			pixels[idx] = byte(x * 16)
			pixels[idx+1] = byte(y * 16)
			pixels[idx+2] = 128
		}
	}

	data, err := c.Encode(pixels, width, height, 100)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	decoded, dw, dh, err := c.Decode(data)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if dw != width || dh != height {
		t.Errorf("decoded dimensions %dx%d, expected %dx%d", dw, dh, width, height)
	}

	if len(decoded) != len(pixels) {
		t.Errorf("decoded pixel length %d, expected %d", len(decoded), len(pixels))
	}
}

func TestQualityFactor_AfterDecode(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	pixels := make([]byte, 16*16*3)
	for i := range pixels {
		pixels[i] = 128
	}

	data, err := c.Encode(pixels, 16, 16, 75)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	_, _, _, err = c.Decode(data)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	q := c.QualityFactor()
	if q <= 0 {
		t.Errorf("QualityFactor() returned %d, expected positive", q)
	}
}

func TestIsBaseline_AfterDecode(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	pixels := make([]byte, 16*16*3)
	for i := range pixels {
		pixels[i] = 128
	}

	data, err := c.Encode(pixels, 16, 16, 75)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	_, _, _, err = c.Decode(data)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if !c.IsBaseline() {
		t.Error("expected baseline JPEG after encoding with standard encoder")
	}
}

// =============================================================================
// Tests: CoefficientExtractor
// =============================================================================

func TestExtract_NilInput(t *testing.T) {
	t.Parallel()

	ce := codec.NewCoefficientExtractor()
	_, err := ce.Extract(nil)
	if err == nil {
		t.Fatal("expected error for nil input")
	}
}

func TestExtract_InvalidJPEG(t *testing.T) {
	t.Parallel()

	ce := codec.NewCoefficientExtractor()
	_, err := ce.Extract([]byte{0x00, 0x01, 0x02, 0x03})
	if err == nil {
		t.Fatal("expected error for invalid JPEG data")
	}
}

func TestExtract_ValidJPEG(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	pixels := make([]byte, 16*16*3)
	for i := range pixels {
		pixels[i] = 128
	}

	data, err := c.Encode(pixels, 16, 16, 75)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	ce := codec.NewCoefficientExtractor()
	coeffs, err := ce.Extract(data)
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}

	if len(coeffs) == 0 {
		t.Error("Extract returned no coefficients")
	}
}

// =============================================================================
// Tests: ImageProcessor - ConvertToYCbCr
// =============================================================================

func TestConvertToYCbCr_NilInput(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	_, err := proc.ConvertToYCbCr(nil, 8, 8)
	if err == nil {
		t.Fatal("expected error for nil input")
	}
}

func TestConvertToYCbCr_InvalidDimensions(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 192)

	tests := []struct {
		name string
		w, h int
	}{
		{"zero_width", 0, 8},
		{"zero_height", 8, 0},
		{"negative_width", -1, 8},
		{"negative_height", 8, -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := proc.ConvertToYCbCr(pixels, tc.w, tc.h)
			if err == nil {
				t.Error("expected error for invalid dimensions")
			}
		})
	}
}

func TestConvertToYCbCr_PixelLengthMismatch(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 10) // Wrong length for 8x8
	_, err := proc.ConvertToYCbCr(pixels, 8, 8)
	if err == nil {
		t.Fatal("expected error for pixel length mismatch")
	}
}

func TestConvertToYCbCr_Valid(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	width, height := 4, 4
	pixels := make([]byte, width*height*3)
	for i := 0; i < len(pixels); i += 3 {
		pixels[i] = 255   // R
		pixels[i+1] = 128 // G
		pixels[i+2] = 64  // B
	}

	ycbcr, err := proc.ConvertToYCbCr(pixels, width, height)
	if err != nil {
		t.Fatalf("ConvertToYCbCr failed: %v", err)
	}

	if len(ycbcr) != len(pixels) {
		t.Errorf("output length %d != input length %d", len(ycbcr), len(pixels))
	}
}

// =============================================================================
// Tests: ImageProcessor - ConvertToRGB
// =============================================================================

func TestConvertToRGB_NilInput(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	_, err := proc.ConvertToRGB(nil, 8, 8)
	if err == nil {
		t.Fatal("expected error for nil input")
	}
}

func TestConvertToRGB_InvalidDimensions(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 192)

	tests := []struct {
		name string
		w, h int
	}{
		{"zero_width", 0, 8},
		{"zero_height", 8, 0},
		{"negative_width", -1, 8},
		{"negative_height", 8, -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := proc.ConvertToRGB(pixels, tc.w, tc.h)
			if err == nil {
				t.Error("expected error for invalid dimensions")
			}
		})
	}
}

func TestConvertToRGB_Valid(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	width, height := 4, 4
	pixels := make([]byte, width*height*3)
	for i := 0; i < len(pixels); i += 3 {
		pixels[i] = 128   // Y
		pixels[i+1] = 128 // Cb
		pixels[i+2] = 128 // Cr
	}

	rgb, err := proc.ConvertToRGB(pixels, width, height)
	if err != nil {
		t.Fatalf("ConvertToRGB failed: %v", err)
	}

	if len(rgb) != len(pixels) {
		t.Errorf("output length %d != input length %d", len(rgb), len(pixels))
	}
}

func TestColorConversion_Roundtrip(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	width, height := 4, 4
	original := make([]byte, width*height*3)
	for i := 0; i < len(original); i += 3 {
		original[i] = 200   // R
		original[i+1] = 100 // G
		original[i+2] = 50  // B
	}

	ycbcr, err := proc.ConvertToYCbCr(original, width, height)
	if err != nil {
		t.Fatalf("ConvertToYCbCr failed: %v", err)
	}

	rgb, err := proc.ConvertToRGB(ycbcr, width, height)
	if err != nil {
		t.Fatalf("ConvertToRGB failed: %v", err)
	}

	// JPEG color conversion is lossy, so allow tolerance
	const tolerance = 3
	for i := 0; i < len(original); i++ {
		diff := int(original[i]) - int(rgb[i])
		if diff < -tolerance || diff > tolerance {
			t.Errorf("pixel %d: original=%d, roundtrip=%d, diff=%d exceeds tolerance",
				i, original[i], rgb[i], diff)
		}
	}
}

// =============================================================================
// Tests: ImageProcessor - CropImage
// =============================================================================

func TestCropImage_NilInput(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	_, _, _, err := proc.CropImage(nil, 8, 8, 3, 1)
	if err == nil {
		t.Fatal("expected error for nil input")
	}
}

func TestCropImage_InvalidDimensions(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 192)

	tests := []struct {
		name string
		w, h int
	}{
		{"zero_width", 0, 8},
		{"zero_height", 8, 0},
		{"negative_width", -1, 8},
		{"negative_height", 8, -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, err := proc.CropImage(pixels, tc.w, tc.h, 3, 1)
			if err == nil {
				t.Error("expected error for invalid dimensions")
			}
		})
	}
}

func TestCropImage_InvalidChannels(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 192)

	_, _, _, err := proc.CropImage(pixels, 8, 8, 0, 1)
	if err == nil {
		t.Fatal("expected error for zero channels")
	}

	_, _, _, err = proc.CropImage(pixels, 8, 8, -1, 1)
	if err == nil {
		t.Fatal("expected error for negative channels")
	}
}

func TestCropImage_NegativeCropSize(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 8*8*3)

	_, _, _, err := proc.CropImage(pixels, 8, 8, 3, -1)
	if err == nil {
		t.Fatal("expected error for negative crop size")
	}
}

func TestCropImage_CropTooLarge(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 8*8*3)

	// Top-left-only crop semantics: cropSize must be strictly less than the
	// smaller of width/height. cropSize=8 on an 8x8 image consumes everything.
	_, _, _, err := proc.CropImage(pixels, 8, 8, 3, 8)
	if err == nil {
		t.Fatal("expected error when crop size removes all pixels")
	}
}

func TestCropImage_PixelLengthMismatch(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 100) // Wrong length for 8x8x3

	_, _, _, err := proc.CropImage(pixels, 8, 8, 3, 1)
	if err == nil {
		t.Fatal("expected error for pixel length mismatch")
	}
}

func TestCropImage_ZeroCropSize(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	width, height, channels := 8, 8, 3
	pixels := make([]byte, width*height*channels)
	for i := range pixels {
		pixels[i] = byte(i % 256)
	}

	cropped, nw, nh, err := proc.CropImage(pixels, width, height, channels, 0)
	if err != nil {
		t.Fatalf("CropImage with crop=0 failed: %v", err)
	}

	if nw != width || nh != height {
		t.Errorf("dimensions changed with crop=0: %dx%d -> %dx%d", width, height, nw, nh)
	}

	if len(cropped) != len(pixels) {
		t.Errorf("cropped length %d != original %d", len(cropped), len(pixels))
	}
}

func TestCropImage_Valid(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	width, height, channels, cropSize := 16, 16, 3, 2
	pixels := make([]byte, width*height*channels)
	for i := range pixels {
		pixels[i] = byte(i % 256)
	}

	cropped, nw, nh, err := proc.CropImage(pixels, width, height, channels, cropSize)
	if err != nil {
		t.Fatalf("CropImage failed: %v", err)
	}

	// Top-left-only crop: dimensions reduce by cropSize, not 2*cropSize.
	expectedW := width - cropSize
	expectedH := height - cropSize
	if nw != expectedW || nh != expectedH {
		t.Errorf("dimensions: got %dx%d, expected %dx%d", nw, nh, expectedW, expectedH)
	}

	expectedLen := expectedW * expectedH * channels
	if len(cropped) != expectedLen {
		t.Errorf("cropped length %d, expected %d", len(cropped), expectedLen)
	}
}

func TestCropImage_VerifyContent(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	width, height, channels, cropSize := 8, 8, 3, 1

	// Create known pixel pattern
	pixels := make([]byte, width*height*channels)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			idx := (y*width + x) * channels
			pixels[idx] = byte(x)
			pixels[idx+1] = byte(y)
			pixels[idx+2] = byte(x + y)
		}
	}

	cropped, nw, _, err := proc.CropImage(pixels, width, height, channels, cropSize)
	if err != nil {
		t.Fatalf("CropImage failed: %v", err)
	}

	// The cropped image should start at (1,1) of the original
	idx := 0
	expectedX := byte(cropSize)
	expectedY := byte(cropSize)
	if cropped[idx] != expectedX || cropped[idx+1] != expectedY {
		t.Errorf("first pixel: got (%d,%d), expected (%d,%d)",
			cropped[idx], cropped[idx+1], expectedX, expectedY)
	}

	// Check a pixel in the middle. Top-left-only crop: post-crop height is
	// (height - cropSize), and original (x,y) maps to cropped (x-cropSize,
	// y-cropSize).
	midX := nw / 2
	midY := (height - cropSize) / 2
	midIdx := (midY*nw + midX) * channels
	origX := byte(midX + cropSize)
	origY := byte(midY + cropSize)
	if cropped[midIdx] != origX || cropped[midIdx+1] != origY {
		t.Errorf("mid pixel: got (%d,%d), expected (%d,%d)",
			cropped[midIdx], cropped[midIdx+1], origX, origY)
	}
}

// =============================================================================
// Tests: ImageProcessor - ApplyBlur
// =============================================================================

func TestApplyBlur_NilInput(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	_, err := proc.ApplyBlur(nil, 8, 8, 3, 0.01)
	if err == nil {
		t.Fatal("expected error for nil input")
	}
}

func TestApplyBlur_InvalidDimensions(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 192)

	tests := []struct {
		name string
		w, h int
	}{
		{"zero_width", 0, 8},
		{"zero_height", 8, 0},
		{"negative_width", -1, 8},
		{"negative_height", 8, -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := proc.ApplyBlur(pixels, tc.w, tc.h, 3, 0.01)
			if err == nil {
				t.Error("expected error for invalid dimensions")
			}
		})
	}
}

func TestApplyBlur_InvalidChannels(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 192)

	_, err := proc.ApplyBlur(pixels, 8, 8, 0, 0.01)
	if err == nil {
		t.Fatal("expected error for zero channels")
	}
}

func TestApplyBlur_InvalidEpsilon(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 8*8*3)

	tests := []struct {
		name    string
		epsilon float64
	}{
		{"nan", math.NaN()},
		{"inf", math.Inf(1)},
		{"neg_inf", math.Inf(-1)},
		{"negative", -0.01},
		{"above_one", 1.01},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := proc.ApplyBlur(pixels, 8, 8, 3, tc.epsilon)
			if err == nil {
				t.Error("expected error for invalid epsilon")
			}
		})
	}
}

func TestApplyBlur_PixelLengthMismatch(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	pixels := make([]byte, 100) // Wrong length for 8x8x3

	_, err := proc.ApplyBlur(pixels, 8, 8, 3, 0.01)
	if err == nil {
		t.Fatal("expected error for pixel length mismatch")
	}
}

func TestApplyBlur_ZeroEpsilon(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	width, height, channels := 8, 8, 3
	pixels := make([]byte, width*height*channels)
	for i := range pixels {
		pixels[i] = byte(i % 256)
	}

	blurred, err := proc.ApplyBlur(pixels, width, height, channels, 0)
	if err != nil {
		t.Fatalf("ApplyBlur with epsilon=0 failed: %v", err)
	}

	if len(blurred) != len(pixels) {
		t.Fatalf("output length %d != input length %d", len(blurred), len(pixels))
	}

	// With epsilon=0, output should equal input
	for i := range pixels {
		if blurred[i] != pixels[i] {
			t.Errorf("pixel %d: blurred=%d, original=%d (epsilon=0 should be identity)",
				i, blurred[i], pixels[i])
			break
		}
	}
}

func TestApplyBlur_SmallEpsilon(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()
	width, height, channels := 8, 8, 3
	pixels := make([]byte, width*height*channels)

	// Create gradient
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			idx := (y*width + x) * channels
			pixels[idx] = byte(x * 32)
			pixels[idx+1] = byte(y * 32)
			pixels[idx+2] = 128
		}
	}

	blurred, err := proc.ApplyBlur(pixels, width, height, channels, 0.01)
	if err != nil {
		t.Fatalf("ApplyBlur failed: %v", err)
	}

	if len(blurred) != len(pixels) {
		t.Errorf("output length %d != input length %d", len(blurred), len(pixels))
	}
}

func TestApplyBlur_OutputLength(t *testing.T) {
	t.Parallel()

	proc := codec.NewImageProcessor()

	tests := []struct {
		name     string
		w, h, ch int
		epsilon  float64
	}{
		{"8x8_rgb", 8, 8, 3, 0.01},
		{"4x4_rgba", 4, 4, 4, 0.05},
		{"16x16_mono", 16, 16, 1, 0.1},
		{"1x1_rgb", 1, 1, 3, 0.01},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pixels := make([]byte, tc.w*tc.h*tc.ch)
			for i := range pixels {
				pixels[i] = 128
			}

			blurred, err := proc.ApplyBlur(pixels, tc.w, tc.h, tc.ch, tc.epsilon)
			if err != nil {
				t.Fatalf("ApplyBlur failed: %v", err)
			}

			if len(blurred) != len(pixels) {
				t.Errorf("output length %d != input length %d", len(blurred), len(pixels))
			}
		})
	}
}

// =============================================================================
// Tests: Constants
// =============================================================================

func TestMaxImageDimension(t *testing.T) {
	t.Parallel()

	if codec.MaxImageDimension <= 0 {
		t.Error("MaxImageDimension should be positive")
	}
}

func TestMaxPixelCount(t *testing.T) {
	t.Parallel()

	if codec.MaxPixelCount <= 0 {
		t.Error("MaxPixelCount should be positive")
	}
}

// =============================================================================
// Fuzz Tests
// =============================================================================

func FuzzApplyBlur(f *testing.F) {
	f.Add(make([]byte, 8*8*3))

	if testing.Short() {
		f.Skip("skipping fuzz test in short mode")
	}

	proc := codec.NewImageProcessor()

	f.Fuzz(func(t *testing.T, pixels []byte) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("ApplyBlur panicked with pixelLen=%d: %v", len(pixels), r)
			}
		}()

		const (
			width    = 8
			height   = 8
			channels = 3
			epsilon  = 0.01
		)

		blurredPixels, err := proc.ApplyBlur(pixels, width, height, channels, epsilon)
		if err == nil {
			if len(blurredPixels) != len(pixels) {
				t.Errorf("output length %d != input length %d", len(blurredPixels), len(pixels))
			}
		}
	})
}

// =============================================================================
// Benchmarks
// =============================================================================

func BenchmarkEncode(b *testing.B) {
	c := codec.NewJPEGCodec()
	width, height := 64, 64
	pixels := make([]byte, width*height*3)
	for i := range pixels {
		pixels[i] = 128
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := c.Encode(pixels, width, height, 75)
		if err != nil {
			b.Fatalf("Encode failed: %v", err)
		}
	}
}

func BenchmarkDecode(b *testing.B) {
	c := codec.NewJPEGCodec()
	width, height := 64, 64
	pixels := make([]byte, width*height*3)
	for i := range pixels {
		pixels[i] = 128
	}

	data, err := c.Encode(pixels, width, height, 75)
	if err != nil {
		b.Fatalf("Encode failed: %v", err)
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, _, _, err := c.Decode(data)
		if err != nil {
			b.Fatalf("Decode failed: %v", err)
		}
	}
}

func BenchmarkApplyBlur(b *testing.B) {
	proc := codec.NewImageProcessor()
	width, height, channels := 64, 64, 3
	pixels := make([]byte, width*height*channels)
	for i := range pixels {
		pixels[i] = 128
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := proc.ApplyBlur(pixels, width, height, channels, 0.01)
		if err != nil {
			b.Fatalf("ApplyBlur failed: %v", err)
		}
	}
}

func BenchmarkCropImage(b *testing.B) {
	proc := codec.NewImageProcessor()
	width, height, channels := 64, 64, 3
	pixels := make([]byte, width*height*channels)
	for i := range pixels {
		pixels[i] = 128
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, _, _, err := proc.CropImage(pixels, width, height, channels, 4)
		if err != nil {
			b.Fatalf("CropImage failed: %v", err)
		}
	}
}

func BenchmarkConvertToYCbCr(b *testing.B) {
	proc := codec.NewImageProcessor()
	width, height := 64, 64
	pixels := make([]byte, width*height*3)
	for i := range pixels {
		pixels[i] = 128
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := proc.ConvertToYCbCr(pixels, width, height)
		if err != nil {
			b.Fatalf("ConvertToYCbCr failed: %v", err)
		}
	}
}

func BenchmarkConvertToRGB(b *testing.B) {
	proc := codec.NewImageProcessor()
	width, height := 64, 64
	pixels := make([]byte, width*height*3)
	for i := range pixels {
		pixels[i] = 128
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := proc.ConvertToRGB(pixels, width, height)
		if err != nil {
			b.Fatalf("ConvertToRGB failed: %v", err)
		}
	}
}
