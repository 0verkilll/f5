// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/0verkilll/jpeg"

	"github.com/0verkilll/f5/embed"
)

// TestCrossEncoderFeasibility proves that F5 embedded into the quantized DCT
// coefficients survives a re-encode through a NON-f5.jar encoder profile
// (optimized Huffman / progressive / no headers) — because the coefficient
// VALUES are preserved, the message extracts intact. This is the basis for
// generating non-standard-encoder F5 test data. Set XENC_COVER to a clean JPEG.
func TestCrossEncoderFeasibility(t *testing.T) {
	cover := os.Getenv("XENC_COVER")
	if cover == "" {
		t.Skip("set XENC_COVER to a clean JPEG cover")
	}
	data, err := os.ReadFile(cover)
	if err != nil {
		t.Fatal(err)
	}
	dec, coeffs, err := loadCoeffs(data)
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("cross-encoder F5 proof — non-f5.jar structure, message intact")
	const pw = "k9"
	if _, err := embed.Embed(coeffs, pw, msg); err != nil {
		t.Fatal(err)
	}
	ints := make([]int, len(coeffs))
	for i, c := range coeffs {
		ints[i] = int(c)
	}
	profiles := []struct {
		opt  jpeg.EncoderOptions
		name string
	}{
		{jpeg.EncoderOptions{OptimizeHuffman: true, DisableComment: true}, "libjpeg-baseline-optimized"},
		{jpeg.EncoderOptions{DisableComment: true}, "baseline-standard-noheaders"},
		{jpeg.EncoderOptions{Progressive: true, OptimizeHuffman: true, DisableComment: true}, "progressive-optimized"},
	}
	for _, p := range profiles {
		t.Run(p.name, func(t *testing.T) {
			opt := p.opt
			stego, err := dec.EncodeCoefficientsWithOptions(ints, &opt)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			_, coeffs2, err := loadCoeffs(stego)
			if err != nil {
				t.Fatalf("re-decode: %v", err)
			}
			got, err := newExtractor().ExtractBytes(coeffs2, pw)
			if err != nil {
				t.Fatalf("extract: %v", err)
			}
			if !bytes.Equal(got, msg) {
				t.Fatalf("message mismatch: got %q want %q", got, msg)
			}
			t.Logf("OK %s — %d bytes, message recovered through a non-f5.jar encoder", p.name, len(stego))
		})
	}
}
