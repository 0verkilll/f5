// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Command encode-example encodes a synthetic image to a JPEG whose bytes match
// the original James R. Weeks / f5.jar encoder, then prints the output size.
//
// Run with `go run ./examples/encode`.
package main

import (
	"fmt"
	"image"
	"image/color"
	"os"

	"github.com/0verkilll/f5/encode"
)

func main() {
	const w, h = 64, 64
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 4), B: 128, A: 255})
		}
	}

	jpegBytes, err := encode.WeeksEncodeToBytes(img, 80)
	if err != nil {
		fmt.Fprintln(os.Stderr, "encode failed:", err)
		os.Exit(1)
	}

	fmt.Printf("encoded %dx%d image to %d JPEG bytes (quality 80)\n", w, h, len(jpegBytes))
}
