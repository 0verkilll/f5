// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/0verkilll/f5/encode"
)

// makeTestJPEG builds a deterministic JPEG carrier large enough to embed a short
// message at the auto-selected k.
func makeTestJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 192, 192
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x + y), G: uint8(x * 2), B: uint8(y * 2), A: 255})
		}
	}
	data, err := encode.WeeksEncodeToBytes(img, 80)
	if err != nil {
		t.Fatalf("encode test JPEG: %v", err)
	}
	return data
}

func TestOpEmbedExtractRoundTrip(t *testing.T) {
	cover := makeTestJPEG(t)
	const pass = "round-trip-pass"
	secret := []byte("hello from the cmd test")

	res, err := opEmbed(cover, pass, secret)
	if err != nil {
		t.Fatalf("opEmbed: %v", err)
	}
	if res.BytesEmbedded != len(secret) {
		t.Fatalf("BytesEmbedded = %d, want %d", res.BytesEmbedded, len(secret))
	}

	got, err := opExtract(res.Output, pass)
	if err != nil {
		t.Fatalf("opExtract: %v", err)
	}
	if !bytes.HasPrefix(got, secret) {
		t.Fatalf("recovered %q does not start with %q", got, secret)
	}
}

func TestOpExtractWrongPassword(t *testing.T) {
	cover := makeTestJPEG(t)
	res, err := opEmbed(cover, "right", []byte("secret"))
	if err != nil {
		t.Fatalf("opEmbed: %v", err)
	}
	got, err := opExtract(res.Output, "wrong")
	// Either an error or garbage is acceptable; recovering the plaintext is not.
	if err == nil && bytes.HasPrefix(got, []byte("secret")) {
		t.Fatal("wrong password recovered the plaintext")
	}
}

func TestOpEmbedJarRoundTrip(t *testing.T) {
	// Build a PNG, embed via the f5.jar-identical pipeline, then recover it.
	const w, h = 160, 128
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x + y), G: uint8(x * 3), B: uint8(y * 2), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}

	const pass = "embed-jar-pass"
	secret := []byte("byte-identical payload")
	stego, err := opEmbedJar(buf.Bytes(), 80, pass, secret)
	if err != nil {
		t.Fatalf("opEmbedJar: %v", err)
	}
	got, err := opExtract(stego, pass)
	if err != nil {
		t.Fatalf("opExtract: %v", err)
	}
	if !bytes.HasPrefix(got, secret) {
		t.Fatalf("recovered %q does not start with %q", got, secret)
	}
}

func TestOpDetectCleanCarrier(t *testing.T) {
	res, err := opDetect(makeTestJPEG(t), 0)
	if err != nil {
		t.Fatalf("opDetect: %v", err)
	}
	if res.Verdict == "" {
		t.Fatal("empty verdict")
	}
}

func TestOpDetectInvalidInput(t *testing.T) {
	if _, err := opDetect([]byte("not a jpeg"), 0); err == nil {
		t.Fatal("expected error for non-JPEG input")
	}
}

func TestOpEncodeFromPNG(t *testing.T) {
	// A tiny PNG-encoded image fed through opEncode (which decodes then re-encodes).
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	res, err := opEncode(buf.Bytes(), 75)
	if err != nil {
		t.Fatalf("opEncode: %v", err)
	}
	if res.Width != 16 || res.Height != 16 {
		t.Fatalf("dimensions = %dx%d, want 16x16", res.Width, res.Height)
	}
	if len(res.Output) == 0 {
		t.Fatal("empty JPEG output")
	}
}
