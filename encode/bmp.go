// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package encode provides James R. Weeks-compatible JPEG encoding functionality.
//
// This file implements WriteBMP24, a minimal 24-bit BMP writer whose output is
// accepted verbatim by the reference f5.jar's net.f5.image.Bmp reader. It exists
// so the same image.Image can drive both pipelines (Go and f5.jar) from
// identical pixels, which is the precondition for byte-identical stego output.

package encode

import (
	"bufio"
	"encoding/binary"
	"image"
	"io"
)

// BMP layout constants for a BITMAPINFOHEADER (40-byte) 24-bit file.
const (
	bmpFileHeaderSize = 14
	bmpInfoHeaderSize = 40
	bmpBitsPerPixel   = 24
	bmpBytesPerPixel  = 3
	// bmpPixelsPerMeter is a benign default DPI (~72) for the resolution fields;
	// net.f5.image.Bmp ignores them, so the exact value is immaterial.
	bmpPixelsPerMeter = 2835
)

// WriteBMP24 writes img to w as a 24-bit, bottom-up, BITMAPINFOHEADER BMP in
// BGR pixel order with each row padded to a 4-byte boundary.
//
// This is the exact shape net.f5.image.Bmp (the reference f5.jar's only BMP
// reader) accepts: a 24-bit true-colour file. macOS sips-produced BMPs use a
// different header/bit-depth and are rejected by that reader. Feeding f5.jar a
// BMP from WriteBMP24 and the same image.Image to EmbedJPEGIdentical guarantees
// both see identical RGB, hence identical YCbCr/DCT/coefficients.
//
// Pixel colours are read via img.At and the standard color.RGBA conversion,
// taking the high byte of each 16-bit channel. The alpha channel is ignored
// (BMP is opaque).
//
//goland:noinspection GoUnusedExportedFunction
func WriteBMP24(w io.Writer, img image.Image) error {
	b := img.Bounds()
	width, height := b.Dx(), b.Dy()

	rowDataSize := width * bmpBytesPerPixel
	padding := (4 - (rowDataSize % 4)) % 4
	rowStride := rowDataSize + padding
	pixelDataSize := rowStride * height
	offBits := bmpFileHeaderSize + bmpInfoHeaderSize
	fileSize := offBits + pixelDataSize

	bw := bufio.NewWriter(w)

	// BITMAPFILEHEADER (14 bytes).
	if _, err := bw.Write([]byte{'B', 'M'}); err != nil {
		return err
	}
	if err := putU32(bw, uint32(fileSize)); err != nil { // #nosec G115 -- non-negative sizes
		return err
	}
	if err := putU32(bw, 0); err != nil { // reserved
		return err
	}
	if err := putU32(bw, uint32(offBits)); err != nil {
		return err
	}

	// BITMAPINFOHEADER (40 bytes).
	if err := putU32(bw, bmpInfoHeaderSize); err != nil {
		return err
	}
	if err := putI32(bw, int32(width)); err != nil { // #nosec G115 -- image dimensions are bounded
		return err
	}
	if err := putI32(bw, int32(height)); err != nil { // #nosec G115 -- image dimensions are bounded
		return err
	}
	if err := putU16(bw, 1); err != nil { // planes
		return err
	}
	if err := putU16(bw, bmpBitsPerPixel); err != nil {
		return err
	}
	if err := putU32(bw, 0); err != nil { // BI_RGB, no compression
		return err
	}
	if err := putU32(bw, uint32(pixelDataSize)); err != nil { // #nosec G115 -- non-negative size
		return err
	}
	if err := putI32(bw, bmpPixelsPerMeter); err != nil { // x ppm
		return err
	}
	if err := putI32(bw, bmpPixelsPerMeter); err != nil { // y ppm
		return err
	}
	if err := putU32(bw, 0); err != nil { // clrUsed
		return err
	}
	if err := putU32(bw, 0); err != nil { // clrImportant
		return err
	}

	// Pixel data: rows bottom-up, channels BGR, 4-byte row padding.
	pad := make([]byte, padding)
	for y := height - 1; y >= 0; y-- {
		for x := 0; x < width; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if err := bw.WriteByte(hiByte(bl)); err != nil {
				return err
			}
			if err := bw.WriteByte(hiByte(g)); err != nil {
				return err
			}
			if err := bw.WriteByte(hiByte(r)); err != nil {
				return err
			}
		}
		if padding > 0 {
			if _, err := bw.Write(pad); err != nil {
				return err
			}
		}
	}

	return bw.Flush()
}

// hiByte returns the high byte of a 16-bit color channel that image/color
// reports as a uint32 in [0, 0xFFFF]. Masking to 8 bits makes the conversion
// provably lossless.
func hiByte(c uint32) byte {
	return byte((c >> 8) & 0xFF)
}

func putU16(w io.Writer, v uint16) error {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	_, err := w.Write(b[:])
	return err
}

func putU32(w io.Writer, v uint32) error {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	_, err := w.Write(b[:])
	return err
}

func putI32(w io.Writer, v int32) error {
	return putU32(w, uint32(v)) // #nosec G115 -- two's-complement round-trip is intentional
}
