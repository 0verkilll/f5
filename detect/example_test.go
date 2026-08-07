// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect_test

import (
	"fmt"

	"github.com/0verkilll/jpeg"

	"github.com/0verkilll/f5/detect"
)

// ExampleAnalyze demonstrates basic F5 detection.
//
// This example shows how to analyze a JPEG image for F5 steganography
// using the Fridrich et al. statistical method.
func ExampleAnalyze() {
	// Create a test JPEG image
	// In real use, this would be loaded from a file
	jpegData := createTestJPEG()
	if jpegData == nil {
		fmt.Println("Failed to create test JPEG")
		return
	}

	// Analyze the image with default options
	result, err := detect.Analyze(jpegData)
	if err != nil {
		fmt.Printf("Analysis error: %v\n", err)
		return
	}

	fmt.Printf("Analysis complete\n")
	fmt.Printf("Has result: %v\n", result != nil)
	fmt.Printf("Beta estimated: %v\n", result.Beta >= 0)

	// Output:
	// Analysis complete
	// Has result: true
	// Beta estimated: true
}

// ExampleDetectF5 demonstrates the simplified F5 detection API.
//
// This example shows the quick detection function that returns
// a simple boolean result with confidence score.
func ExampleDetectF5() {
	// Create a test JPEG
	jpegData := createTestJPEG()
	if jpegData == nil {
		fmt.Println("Failed to create test JPEG")
		return
	}

	// Quick detection
	_, confidence, err := detect.DetectF5(jpegData)
	if err != nil {
		fmt.Printf("Detection error: %v\n", err)
		return
	}

	fmt.Printf("Detection complete\n")
	fmt.Printf("Has confidence: %v\n", confidence >= 0)

	// Output:
	// Detection complete
	// Has confidence: true
}

// ExampleAnalyze_withOptions demonstrates analysis with custom options.
//
// This example shows how to configure the analysis parameters
// for specific detection scenarios using functional options.
func ExampleAnalyze_withOptions() {
	// Create a test JPEG
	jpegData := createTestJPEG()
	if jpegData == nil {
		fmt.Println("Failed to create test JPEG")
		return
	}

	// Analyze with custom threshold (higher = fewer false positives)
	result, err := detect.Analyze(jpegData,
		detect.WithThreshold(0.15),
	)
	if err != nil {
		fmt.Printf("Analysis error: %v\n", err)
		return
	}

	fmt.Printf("Analysis with custom options complete\n")
	fmt.Printf("Has result: %v\n", result != nil)

	// Output:
	// Analysis with custom options complete
	// Has result: true
}

// Example demonstrates beta (modification rate) concepts.
//
// This example shows how beta values indicate embedding levels.
// Beta represents the proportion of coefficients modified during embedding.
func Example() {
	// Example beta values and their interpretation
	betas := []float64{0.0, 0.05, 0.10, 0.15, 0.25}

	fmt.Println("Beta interpretation:")
	for _, beta := range betas {
		var interpretation string
		switch {
		case beta < 0.05:
			interpretation = "Clean image (no embedding detected)"
		case beta < 0.10:
			interpretation = "Low embedding rate"
		case beta < 0.20:
			interpretation = "Moderate embedding rate"
		default:
			interpretation = "High embedding rate"
		}
		fmt.Printf("  beta=%.2f: %s\n", beta, interpretation)
	}

	// Output:
	// Beta interpretation:
	//   beta=0.00: Clean image (no embedding detected)
	//   beta=0.05: Low embedding rate
	//   beta=0.10: Moderate embedding rate
	//   beta=0.15: Moderate embedding rate
	//   beta=0.25: High embedding rate
}

// createTestJPEG creates a valid JPEG image for testing.
// Returns a 64x64 RGB JPEG with sufficient size for calibration-based analysis.
func createTestJPEG() []byte {
	// Create RGB image data (64x64)
	width, height := 64, 64
	img := jpeg.NewImageData(width, height, jpeg.ColorSpaceRGB)

	// Fill with gradient pattern to create varied DCT coefficients
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			idx := (y*width + x) * 3
			img.Pixels[idx] = uint8((x * 255) / width)    // R
			img.Pixels[idx+1] = uint8((y * 255) / height) // G
			img.Pixels[idx+2] = uint8(128)                // B
		}
	}

	// Create baseline encoder with quality 75
	opts := jpeg.DefaultEncoderOptions()
	opts.Quality = 75

	encoder, err := jpeg.NewEncoder(jpeg.FormatBaselineJPEG, opts)
	if err != nil {
		return nil
	}

	data, err := encoder.Encode(img)
	if err != nil {
		return nil
	}

	return data
}
