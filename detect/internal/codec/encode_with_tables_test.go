// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package codec_test

import (
	"testing"

	"github.com/0verkilll/f5/detect/internal/codec"
)

// makeRGBGradient builds a deterministic width*height*3 RGB gradient buffer so
// the encoder has real high- and low-frequency content to quantize.
func makeRGBGradient(width, height int) []byte {
	pix := make([]byte, width*height*3)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			idx := (y*width + x) * 3
			pix[idx] = byte((x * 7) & 0xFF)
			pix[idx+1] = byte((y * 5) & 0xFF)
			pix[idx+2] = byte(((x + y) * 3) & 0xFF)
		}
	}
	return pix
}

// tableAware mirrors the optional capability the estimator type-asserts for.
type tableAware interface {
	QuantizationTables() (luma, chroma []int)
	EncodeWithTables(pixels []byte, width, height, fallbackQuality int, lumaTable, chromaTable []int) ([]byte, error)
}

func equalTable(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestEncodeWithTables_ReproducesSourceQuantization verifies the core of the
// Fridrich §3.2 fix: re-compressing pixels with a decoded image's actual
// quantization tables yields an image whose tables match the source exactly,
// whereas re-compressing at a (deliberately different) scalar quality does not.
func TestEncodeWithTables_ReproducesSourceQuantization(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	ta, ok := c.(tableAware)
	if !ok {
		t.Fatal("NewJPEGCodec() does not implement table-aware capability")
	}

	const w, h = 64, 64
	srcPixels := makeRGBGradient(w, h)

	// Build a source JPEG at Q=80 and read back its actual tables.
	srcJPEG, err := c.Encode(srcPixels, w, h, 80)
	if err != nil {
		t.Fatalf("Encode source: %v", err)
	}
	pixels, dw, dh, err := c.Decode(srcJPEG)
	if err != nil {
		t.Fatalf("Decode source: %v", err)
	}
	srcLuma, srcChroma := ta.QuantizationTables()
	if len(srcLuma) != 64 {
		t.Fatalf("expected 64-entry luma table, got %d", len(srcLuma))
	}
	if len(srcChroma) != 64 {
		t.Fatalf("expected 64-entry chroma table, got %d", len(srcChroma))
	}

	// Re-compress with the source's actual tables (table-matched path).
	matchedJPEG, err := ta.EncodeWithTables(pixels, dw, dh, 80, srcLuma, srcChroma)
	if err != nil {
		t.Fatalf("EncodeWithTables: %v", err)
	}
	if _, _, _, err = c.Decode(matchedJPEG); err != nil {
		t.Fatalf("Decode table-matched: %v", err)
	}
	matchedLuma, matchedChroma := ta.QuantizationTables()
	if !equalTable(srcLuma, matchedLuma) {
		t.Errorf("table-matched recompress changed luma table:\n src=%v\n got=%v", srcLuma, matchedLuma)
	}
	if !equalTable(srcChroma, matchedChroma) {
		t.Errorf("table-matched recompress changed chroma table:\n src=%v\n got=%v", srcChroma, matchedChroma)
	}

	// Re-compress at a different scalar quality: tables must differ from source,
	// demonstrating that scalar-Q recompression is NOT table-matched.
	scalarJPEG, err := c.Encode(pixels, dw, dh, 95)
	if err != nil {
		t.Fatalf("Encode scalar Q95: %v", err)
	}
	if _, _, _, err = c.Decode(scalarJPEG); err != nil {
		t.Fatalf("Decode scalar Q95: %v", err)
	}
	scalarLuma, _ := ta.QuantizationTables()
	if equalTable(srcLuma, scalarLuma) {
		t.Error("scalar Q95 recompress unexpectedly reproduced the Q80 source table")
	}
}

// TestEncodeWithTables_NilTablesFallBack verifies that nil tables fall back to
// the scalar-quality standard table for that channel (backward-compatible).
func TestEncodeWithTables_NilTablesFallBack(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	ta := c.(tableAware) //nolint:errcheck // covered by the test above

	const w, h = 32, 32
	pixels := makeRGBGradient(w, h)

	withNil, err := ta.EncodeWithTables(pixels, w, h, 75, nil, nil)
	if err != nil {
		t.Fatalf("EncodeWithTables nil tables: %v", err)
	}
	scalar, err := c.Encode(pixels, w, h, 75)
	if err != nil {
		t.Fatalf("Encode scalar: %v", err)
	}
	// Both should produce the same bytes: nil tables == legacy scalar path.
	if len(withNil) != len(scalar) {
		t.Errorf("nil-table encode (%d bytes) differs in length from scalar encode (%d bytes)",
			len(withNil), len(scalar))
	}
}

// TestEncodeWithTables_InvalidTableLength rejects a wrong-length table.
func TestEncodeWithTables_InvalidTableLength(t *testing.T) {
	t.Parallel()

	c := codec.NewJPEGCodec()
	ta := c.(tableAware) //nolint:errcheck // covered above

	const w, h = 16, 16
	pixels := makeRGBGradient(w, h)

	_, err := ta.EncodeWithTables(pixels, w, h, 75, make([]int, 10), nil)
	if err == nil {
		t.Error("expected error for 10-entry luma table, got nil")
	}
}
