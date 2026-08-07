// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package encode provides James R. Weeks-compatible JPEG encoding functionality.
//
// This file implements EmbedJPEGIdentical, a one-shot helper that produces an
// F5 stego JPEG that is byte-for-byte identical to the reference Westfeld
// f5.jar encoder when fed the same pixels, quality, password, and message.

package encode

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"

	"github.com/0verkilll/f5/embed"
)

// blockCoeffCount is the number of DCT coefficients per 8x8 block.
const blockCoeffCount = 64

// EmbedJPEGIdentical encodes img to a baseline JPEG and embeds message with the
// F5 algorithm, producing output that is byte-for-byte identical to the
// reference Westfeld f5.jar encoder for the same inputs.
//
// The pipeline runs the James/Weeks encoder twice over the same pixels:
//
//  1. Pass one taps every quantized 8x8 DCT block in MCU-interleaved encode
//     order and concatenates the 64 zigzag-ordered coefficients of each block
//     into a single flat slice. This is exactly the coefficient array f5.jar's
//     modified JpegEncoder builds before embedding, so no de-zigzag or block
//     re-ordering is needed here: embed.Embed maps each raw shuffled (raster)
//     index to its zigzag slot internally.
//  2. embed.Embed applies the F5 permutative-straddling matrix encoding in
//     place, yielding f5.jar-identical modified coefficients.
//  3. Pass two re-encodes the same pixels with an injection tap that overwrites
//     each block with the modified coefficients, and captures the entropy-coded
//     bytes.
//
// Because both passes share the deterministic James-compatible encoder (4:2:0
// chroma, canonical Huffman tables, the f5.jar JFIF/COM/DQT/SOF/DHT/SOS
// headers), the only image-dependent variation is in the coefficient data,
// which step two makes identical to f5.jar.
//
// To reproduce f5.jar's reference output for verification, feed f5.jar a BMP
// written with WriteBMP24 from the same image.Image; identical RGB in both
// pipelines yields identical YCbCr, DCT, and quantized coefficients.
//
// Parameters:
//   - img: the cover image (any image.Image; converted to YCbCr 4:2:0)
//   - quality: JPEG quality 1..100 (IJG scale, same as f5.jar's -q)
//   - password: F5 PRNG seed (same as f5.jar's -p); must not be empty
//   - message: the secret payload (max 8,388,607 bytes)
//
// Returns the stego JPEG bytes, or an error if encoding or embedding fails
// (for example, the message exceeds the cover's F5 capacity).
//
//goland:noinspection GoUnusedExportedFunction
func EmbedJPEGIdentical(img image.Image, quality int, password string, message []byte) ([]byte, error) {
	return EmbedJPEGWithOptions(img, quality, password, message)
}

// EmbedJPEGWithOptions is EmbedJPEGIdentical with extra encoder options applied to
// the final (pass-two) encode. The F5 embedding into the DCT coefficients is
// unchanged — the options affect only how the output JPEG is framed. The intended
// use is WithPixelKnotHeaders (and/or WithoutAPP0 / WithoutComment) to produce
// PixelKnot-style stego JPEGs whose coefficients carry the same F5 payload as
// f5.jar but whose header omits the APP0 and COM markers. With no options it is
// byte-identical to EmbedJPEGIdentical.
//
// Callers should not pass WithBlockTap here: pass two installs its own coefficient
// injection tap and an external tap would override it.
func EmbedJPEGWithOptions(img image.Image, quality int, password string, message []byte, opts ...Option) ([]byte, error) {
	if img == nil {
		return nil, errors.New("image cannot be nil")
	}

	// Pass one: collect zigzag-ordered coefficients in MCU encode order. The
	// total block count is known from the image geometry, so the slice is
	// preallocated to avoid repeated growth.
	coeffs := make([]int16, 0, estimateCoeffCount(img.Bounds()))
	collect := func(_ int, _ bool, block *[64]int) {
		for i := 0; i < blockCoeffCount; i++ {
			coeffs = append(coeffs, int16(block[i])) // #nosec G115 -- quantized DCT coefficients fit int16
		}
	}
	collectEnc, err := NewWeeksEncoderWithOptions(noopWriter{}, quality, WithBlockTap(collect))
	if err != nil {
		return nil, err
	}
	if encErr := collectEnc.Encode(img); encErr != nil {
		return nil, encErr
	}

	// Embed in place. embed.Embed produces f5.jar-identical modified
	// coefficients for the same password and message.
	if _, embedErr := embed.Embed(coeffs, password, message); embedErr != nil {
		return nil, embedErr
	}

	// Pass two: re-encode the same pixels, injecting the modified coefficients
	// block by block in the same encode order, and capture the output bytes.
	// Both passes encode the same image at the same quality in the same mode, so
	// the block geometry is identical and base+blockCoeffCount stays in range. The
	// bounds guard turns any future divergence into a returned error rather than an
	// out-of-range panic (the tap is invoked sequentially, so the closure state is
	// race-free).
	var blockIdx int
	var injectErr error
	inject := func(_ int, _ bool, block *[64]int) {
		base := blockIdx * blockCoeffCount
		if base+blockCoeffCount > len(coeffs) {
			if injectErr == nil {
				injectErr = fmt.Errorf("embedjpeg: injection block %d overruns the %d-coefficient pass-one buffer (encode geometry diverged)", blockIdx, len(coeffs))
			}
			return
		}
		for i := 0; i < blockCoeffCount; i++ {
			block[i] = int(coeffs[base+i])
		}
		blockIdx++
	}
	var out bytes.Buffer
	out.Grow(estimateCoeffCount(img.Bounds()))
	// The injection tap must come first; caller-supplied opts (e.g. header
	// omission) are applied after and are not expected to touch the block tap.
	injectOpts := append([]Option{WithBlockTap(inject)}, opts...)
	injectEnc, err := NewWeeksEncoderWithOptions(&out, quality, injectOpts...)
	if err != nil {
		return nil, err
	}
	if encErr := injectEnc.Encode(img); encErr != nil {
		return nil, encErr
	}
	if injectErr != nil {
		return nil, injectErr
	}
	return out.Bytes(), nil
}

// estimateCoeffCount returns the number of quantized DCT coefficients the
// James 4:2:0 encoder produces for an image of the given bounds: 6 blocks
// (4 Y + 1 Cb + 1 Cr) per 16x16 MCU, times 64 coefficients per block. The
// value is an upper-bound-friendly preallocation hint, not a correctness
// requirement; the taps append/index against the true count.
func estimateCoeffCount(b image.Rectangle) int {
	w, h := b.Dx(), b.Dy()
	mcuCols := int(math.Ceil(float64(w) / 16.0))
	mcuRows := int(math.Ceil(float64(h) / 16.0))
	const blocksPerMCU = 6
	return mcuCols * mcuRows * blocksPerMCU * blockCoeffCount
}

// noopWriter discards all writes. Pass one only needs the tap side effect, not
// the JPEG byte stream, so the entropy output is thrown away.
type noopWriter struct{}

// Write satisfies io.Writer by discarding p and reporting full success.
func (noopWriter) Write(p []byte) (int, error) { return len(p), nil }
