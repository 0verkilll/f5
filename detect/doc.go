// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package steganalysis provides statistical detection of F5 steganography in JPEG images.
//
// This package implements the Fridrich et al. "Breaking F5" attack, a statistical method
// for detecting hidden messages in JPEG images encoded using the F5 steganographic algorithm.
// The attack estimates the modification rate (beta) by analyzing DCT coefficient histograms
// and comparing them to estimated cover-image histograms.
//
// # Quick Start
//
// Basic F5 detection:
//
//	result, err := steganalysis.Analyze(jpegData)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	if result.IsClean {
//	    fmt.Println("Image appears clean")
//	} else {
//	    fmt.Printf("Detected hidden message: ~%d bytes\n", result.MessageLength.MessageBytes)
//	}
//
// Simple detection with boolean result:
//
//	detected, confidence, err := steganalysis.DetectF5(jpegData)
//	if detected {
//	    fmt.Printf("F5 steganography detected (confidence: %.2f)\n", confidence)
//	}
//
// # Edge Cases and Boundary Conditions
//
// This section documents the edge cases handled by the steganalysis package.
// Understanding these cases is important for proper error handling and result interpretation.
//
// ## Empty and Nil Inputs
//
// All functions validate nil and empty inputs:
//   - nil image data: returns ErrImageNil
//   - empty image data (len=0): returns ErrImageEmpty
//   - nil histograms: returns ErrEmptyHistograms
//   - empty histogram maps: treated as zero counts for all values
//
// ## Numeric Edge Cases
//
// Beta estimation handles several numeric edge cases:
//   - Division by zero: returns beta=0.0 with confidence=0.0 (denominator < 1e-10)
//   - Negative beta: clamped to 0.0 (indicates estimation error)
//   - Beta > 1.0: clamped to 1.0 (theoretically impossible)
//   - NaN/Inf results: validated and return appropriate errors
//
// ## Image Validation
//
// The package validates JPEG images against these constraints:
//   - Minimum size: 10 bytes (MinImageSize constant)
//   - Maximum size: 100 MB (MaxImageSize constant)
//   - SOI marker: must be present at bytes 0-1 (0xFF 0xD8)
//   - EOI marker: must be present near end of file (0xFF 0xD9)
//   - Baseline JPEG (SOF0): analyzed directly
//   - Progressive JPEG (SOF2): losslessly transcoded to baseline before
//     analysis (the jpegtran "-optimize" reversal — bit-exact in the DCT
//     coefficient domain, so β is unchanged). This handles carriers that
//     have been repackaged into progressive form, e.g. by social platforms
//     that losslessly re-encode uploads. Disable via WithProgressiveSupport(false).
//   - Maximum dimensions: 65535 x 65535 pixels (MaxImageDimension)
//
// ## Quality Factor Detection
//
// Quality factor detection has these limitations:
//   - Quality 0: cannot be detected (treated as invalid)
//   - Quality 1: cannot be reliably detected (pattern collisions)
//   - Quality 100: cannot be reliably detected (pattern collisions)
//   - Non-standard tables: returns quality=0 with error
//
// ## DCT Coefficient Range
//
// The Fridrich attack analyzes coefficients in range [-5, +5]:
//   - CoeffRangeMin = -5
//   - CoeffRangeMax = 5
//   - Coefficients outside this range are ignored in histograms
//   - Reading absent histogram entries returns 0 (Go map semantics)
//
// ## Double Compression Detection
//
// Double compression is detected when:
//   - Best calibration quality differs from detected quality by >= 5
//   - This triggers recalibration with the detected first-pass quality
//   - DoubleCompressionThreshold = 3
//
// ## Shrinkage Probability
//
// Shrinkage probability is clamped to [0.0, 1.0]:
//   - Negative shrinkage (estimation error): clamped to 0.0
//   - Shrinkage > 1.0 (impossible): clamped to 1.0
//
// ## Matrix Embedding Parameter (k)
//
// The matrix embedding parameter k must be in range [1, 9] per the F5 spec
// (Westfeld 2001, Table 1; Liu et al. 2020, Table 2):
//   - k=1: W(1) = 2.00 (1 bit per change, n=1)
//   - k=2: W(2) = 2.67 (2.67 bits per change, n=3)
//   - k=3: W(3) = 3.43 (3.43 bits per change, n=7)
//   - k=4: W(4) = 4.27 (4.27 bits per change, n=15)
//   - k=5: W(5) = 5.16 (5.16 bits per change, n=31)
//   - k=6: W(6) = 6.09 (6.09 bits per change, n=63)
//   - k=7: W(7) = 7.06 (7.06 bits per change, n=127)
//   - k=8: W(8) = 8.03 (8.03 bits per change, n=255)
//   - k=9: W(9) = 9.02 (9.02 bits per change, n=511)
//   - k < 1 or k > 9: returns ErrMatrixKOutOfRange
//
// ## Crop and Blur Parameters
//
// Default crop and blur parameters from the Fridrich paper:
//   - DefaultCropPixels = 4 (origin shift from the top-left, per Fridrich
//     §3.2 "crop the image by 4 columns / shift by 4 pixels in both
//     directions" — NOT a symmetric four-sided trim)
//   - DefaultBlurEpsilon = 0.01 (blur kernel weight, ε in the 3×3 kernel
//     where central = 1−4ε and edge-neighbour = ε)
//   - Crop size >= image dimension/2: returns ErrCropTooLarge
//   - Epsilon must be in [0, 1] and finite
//
// ## Integer Overflow Prevention
//
// The package prevents integer overflow in dimension calculations:
//   - width * height is checked for overflow before calculation
//   - width * height * channels is checked for overflow
//   - Maximum dimensions prevent overflow in all supported operations
//
// ## Quality Factor Reliability
//
// The Fridrich steganalysis method's accuracy depends heavily on JPEG quality factor.
// The QualityReliability field in AnalysisResult indicates the reliability tier:
//
//   - ReliabilityOptimal (Q=60-91): Paper's validated working range. Detection and
//     beta estimation are reliable.
//   - ReliabilityDegraded (Q=33-59): Detection works but with reduced accuracy.
//     The paper notes that quality factors below 60 produce less accurate results.
//   - ReliabilityUnreliable (Q=92-100): Near-lossless quantization means the
//     crop-and-recompress calibration cannot effectively distinguish stego from
//     cover histograms. Results should be treated with extreme caution.
//   - ReliabilityInsufficient (Q=1-32): Aggressive quantization zeros out nearly
//     all AC coefficients, leaving insufficient capacity for F5 embedding.
//   - ReliabilityUnknown (Q=0): Quality could not be determined.
//
// The Warnings field contains structured warnings when quality is outside the
// optimal range. Each warning has a Code (for programmatic handling) and a
// human-readable Message.
//
// Confidence is automatically scaled by quality reliability: full confidence
// (multiplier=1.0) is only granted for the optimal range. Degraded quality
// reduces confidence proportionally.
//
// ## Confidence Values
//
// Confidence values are always in [0.0, 1.0]:
//   - Derived from the denominator magnitude in the least-squares formula
//   - Normalized using log10 scale and scaled by quality reliability
//   - Higher values indicate more reliable estimates
//   - Very low confidence (< 0.5) suggests unreliable results
//
// ## Thread Safety
//
// All implementations are safe for concurrent use:
//   - No mutable shared state in core components
//   - Each analysis operation is independent
//   - Logger configuration is protected by mutex
//
// # Algorithm Constants
//
// Key constants from the Fridrich paper are defined in interfaces.go:
//   - DefaultBetaThreshold = 0.125 (for 10^-8 false positive rate)
//   - DefaultCropPixels = 4 (top-left origin shift, not a four-sided trim)
//   - DefaultBlurEpsilon = 0.01 (blur strength)
//   - FrequencyBandMode12 = 1  (paper mode (1,2); 0-indexed (0,1))
//   - FrequencyBandMode21 = 8  (paper mode (2,1); 0-indexed (1,0))
//   - FrequencyBandMode22 = 9  (paper mode (2,2); 0-indexed (1,1))
//
// # Related Packages
//
// The StegoKit toolkit provides several related packages:
//
// F5 steganography implementation:
//   - github.com/0verkilll/f5stegokit - F5 embedding and extraction
//
// Other JPEG steganography packages:
//   - github.com/0verkilll/jsteg - JSteg algorithm (simpler, less secure)
//   - github.com/0verkilll/outguess - OutGuess with histogram preservation
//   - github.com/0verkilll/jphide - JPHide with Blowfish encryption
//
// Detection frameworks:
//   - github.com/0verkilll/stegdetect - Unified detection interface
//   - github.com/0verkilll/stegdetectclone - stegdetect tool clone
//   - github.com/0verkilll/stegexposeclone - StegExpose tool clone
//
// Pure Go JPEG codec:
//   - github.com/0verkilll/jpeg - JPEG encoding/decoding with DCT access
//
// # Reference
//
// Fridrich, J., Goljan, M., & Hogea, D. (2002). "Steganalysis of JPEG Images:
// Breaking the F5 Algorithm." 5th Information Hiding Workshop.
package detect
