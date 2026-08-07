// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"testing"

	"github.com/0verkilll/f5/encode"
)

func gradientImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x*2 + y), G: uint8(x * 3), B: uint8(y * 2), A: 255})
		}
	}
	return img
}

func sigByName(r *SignatureReport, name string) Signature {
	for _, s := range r.Signatures {
		if s.Name == name {
			return s
		}
	}
	return Signature{}
}

func TestSignaturesWeeksEncoder(t *testing.T) {
	b, err := encode.WeeksEncodeToBytes(gradientImage(128, 128), 80)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	r, err := Signatures(b)
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	if !r.CarrierViable {
		t.Fatal("Weeks JPEG should be a viable carrier")
	}
	for _, name := range []string{"decodable_format", "embedding_capacity", "chroma_420", "weeks_app0", "weeks_com", "ijg_quant_tables"} {
		if !sigByName(r, name).Matched {
			t.Errorf("signature %q should match on a Weeks-encoded JPEG", name)
		}
	}
	if r.Score < 0.99 {
		t.Errorf("Weeks JPEG score = %.3f, want ~1.0", r.Score)
	}
	if r.StandardQuality != 80 {
		t.Errorf("StandardQuality = %d, want 80", r.StandardQuality)
	}
}

func TestSignaturesStdlibJPEG(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, gradientImage(96, 96), &jpeg.Options{Quality: 75}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	r, err := Signatures(buf.Bytes())
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	// The James-specific markers must NOT fire on a stdlib JPEG.
	if sigByName(r, "weeks_app0").Matched {
		t.Error("weeks_app0 should not match stdlib JPEG (it writes no APP0 here)")
	}
	if sigByName(r, "weeks_com").Matched {
		t.Error("weeks_com should not match stdlib JPEG")
	}
	// Generic structural signatures still describe the image.
	if !sigByName(r, "decodable_format").Matched {
		t.Error("stdlib JPEG is baseline")
	}
	if r.Score >= 0.65 {
		t.Errorf("stdlib JPEG score = %.3f, should be well below a Weeks JPEG", r.Score)
	}
}

func TestSignaturesSolidColorHasNoCapacity(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255}) // solid white
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	r, err := Signatures(buf.Bytes())
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	if sigByName(r, "embedding_capacity").Matched {
		t.Error("a solid-white image has no usable AC coefficients; embedding_capacity must not match")
	}
	if r.CarrierViable {
		t.Error("a solid-colour image cannot be an F5 carrier")
	}
}

func TestSignaturesProgressiveIsDecodable(t *testing.T) {
	// Minimal progressive frame header (SOF2): the format is F5-decodable
	// (coefficients survive a lossless baseline transcode), so decodable_format
	// matches. This synthetic frame carries no real coefficients, so once we
	// measure capacity on the transcoded baseline it correctly reads as having
	// no embedding room — an empty frame is not a viable carrier.
	prog := []byte{0xFF, 0xD8,
		0xFF, 0xC2, 0x00, 0x0B, 0x08, 0x00, 0x10, 0x00, 0x10, 0x01, 0x01, 0x11, 0x00, // SOF2, 1 component
		0xFF, 0xDA, 0x00, 0x02}
	r, err := Signatures(prog)
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	if !sigByName(r, "decodable_format").Matched {
		t.Error("progressive JPEG should match decodable_format")
	}
}

// TestSignaturesProgressiveMeasuresCapacity verifies the fix that a real
// progressive carrier has its embedding capacity measured on the losslessly
// transcoded baseline instead of reporting "not measured".
func TestSignaturesProgressiveMeasuresCapacity(t *testing.T) {
	data, err := os.ReadFile("testdata/f5passthrew.jpg") // a real SOF2 progressive JPEG
	if err != nil {
		t.Skip("f5passthrew.jpg not available")
	}
	r, err := Signatures(data)
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	capSig := sigByName(r, "embedding_capacity")
	if !capSig.Matched {
		t.Errorf("progressive carrier should have measurable capacity, got %q", capSig.Detail)
	}
	if !strings.Contains(capSig.Detail, "after lossless baseline transcode") {
		t.Errorf("capacity detail should note the transcode, got %q", capSig.Detail)
	}
	if !r.CarrierViable {
		t.Error("a content-bearing progressive JPEG is a viable F5 carrier")
	}
}

func TestSignaturesLosslessNotViable(t *testing.T) {
	// Lossless frame (SOF3): the DCT coefficients an F5 payload would live in
	// do not exist, so the carrier is not viable.
	loss := []byte{0xFF, 0xD8,
		0xFF, 0xC3, 0x00, 0x0B, 0x08, 0x00, 0x10, 0x00, 0x10, 0x01, 0x01, 0x11, 0x00, // SOF3
		0xFF, 0xDA, 0x00, 0x02}
	r, err := Signatures(loss)
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	if sigByName(r, "decodable_format").Matched {
		t.Error("lossless JPEG must not match decodable_format")
	}
	if r.CarrierViable {
		t.Error("lossless JPEG cannot carry F5")
	}
}

func TestSignaturesRejectsNonJPEG(t *testing.T) {
	if _, err := Signatures([]byte("definitely not a jpeg")); err == nil {
		t.Fatal("expected error for non-JPEG input")
	}
}
