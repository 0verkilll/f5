// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Command detect-example runs the Fridrich (2002) statistical F5 detector over a
// freshly encoded, clean JPEG and prints the verdict. A clean carrier should not
// be flagged as containing an F5 payload.
//
// Run with `go run ./examples/detect`.
package main

import (
	"fmt"
	"image"
	"image/color"
	"os"

	"github.com/0verkilll/f5/detect"
	"github.com/0verkilll/f5/encode"
)

func main() {
	// Build a clean JPEG carrier to analyze.
	img := image.NewRGBA(image.Rect(0, 0, 96, 96))
	for y := 0; y < 96; y++ {
		for x := 0; x < 96; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x*2 + y), G: uint8(y * 2), B: 64, A: 255})
		}
	}
	jpegBytes, err := encode.WeeksEncodeToBytes(img, 75)
	if err != nil {
		fmt.Fprintln(os.Stderr, "encode failed:", err)
		os.Exit(1)
	}

	// Boolean, court-safe detection.
	detected, confidence, err := detect.DetectF5(jpegBytes)
	if err != nil {
		fmt.Fprintln(os.Stderr, "detect failed:", err)
		os.Exit(1)
	}
	fmt.Printf("DetectF5: detected=%v confidence=%.3f\n", detected, confidence)

	// Full analysis with the modification-rate estimate and tri-state verdict.
	result, err := detect.Analyze(jpegBytes)
	if err != nil {
		fmt.Fprintln(os.Stderr, "analyze failed:", err)
		os.Exit(1)
	}
	fmt.Printf("Analyze: verdict=%s beta=%.4f quality=%d confidence=%.3f\n",
		result.Verdict, result.Beta, result.Quality, result.Confidence)
}
