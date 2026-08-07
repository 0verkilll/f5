// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"fmt"

	"github.com/0verkilll/jpeg"
)

// normalizeToBaseline returns a baseline JPEG carrying the SAME quantized DCT
// coefficients as data. Baseline inputs are returned unchanged; progressive
// (SOF2) inputs are LOSSLESSLY transcoded to baseline.
//
// Progressive and baseline JPEG encode the identical quantized DCT
// coefficients — they differ only in scan/entropy-coding arrangement — so a
// progressive→baseline transcode preserves an F5 payload exactly. This lets the
// detector classify F5 stego that was re-saved as progressive (e.g. by a chat
// app or web optimizer) instead of treating it as unreadable.
func normalizeToBaseline(data []byte) ([]byte, error) {
	if !isProgressiveJPEG(data) {
		return data, nil // baseline (or non-JPEG; the decoder reports the real error)
	}
	dec := jpeg.NewStandardDecoder()
	coeffs, err := dec.ExtractCoefficients(data) // handles progressive
	if err != nil {
		return nil, fmt.Errorf("gate: progressive decode: %w", err)
	}
	// EncodeCoefficients re-emits a baseline JPEG using the metadata the decoder
	// just captured (dimensions, component count, subsampling, quant tables),
	// preserving every coefficient value.
	out, err := dec.EncodeCoefficients(coeffs)
	if err != nil {
		return nil, fmt.Errorf("gate: baseline re-encode: %w", err)
	}
	return out, nil
}

// isProgressiveJPEG reports whether data carries an SOF2 (0xFFC2) progressive
// frame header, walking only the marker segments (entropy data can contain
// stray 0xFFC2 byte pairs).
func isProgressiveJPEG(data []byte) bool {
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		return false
	}
	i := 2
	for i+1 < len(data) {
		if data[i] != 0xFF {
			i++
			continue
		}
		marker := data[i+1]
		switch {
		case marker == 0xFF: // fill byte
			i++
			continue
		case marker == 0xC2: // SOF2 — progressive DCT
			return true
		case marker == 0xD9, marker == 0xDA: // EOI / SOS — stop before entropy data
			return false
		case marker >= 0xD0 && marker <= 0xD7, marker == 0x01, marker == 0x00:
			i += 2
			continue
		}
		if i+3 >= len(data) {
			return false
		}
		segLen := int(data[i+2])<<8 | int(data[i+3])
		if segLen < 2 {
			return false
		}
		i += 2 + segLen
	}
	return false
}
