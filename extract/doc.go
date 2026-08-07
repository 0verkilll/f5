// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package extract implements the F5 steganographic algorithm for extracting
// hidden messages from JPEG DCT coefficients.
//
// The F5 algorithm was developed by Andreas Westfeld (2001) and is designed
// to resist both visual and statistical detection attacks while maintaining
// high embedding capacity. This implementation produces byte-identical output
// to the Java reference implementation for interoperability.
//
// # Algorithm Overview
//
// F5 extraction reverses the embedding process:
//   - Jsteg: LSB replacement (detectable via chi-square attack)
//   - F3: Decrements instead of overwrites (detectable via even coefficient surplus)
//   - F4: Sign-based encoding (resistant to statistical attacks)
//   - F5: F4 + matrix encoding + permutative straddling (optimal efficiency)
//
// The extraction process follows these steps:
//  1. Seed PRNG with password bytes
//  2. Generate Fisher-Yates permutation of coefficient indices
//  3. Extract 32-bit header (k parameter and file size) from permuted coefficients
//  4. XOR header with PRNG bytes to decode
//  5. Extract message bits using matrix decoding with parameter k
//  6. XOR message bytes with PRNG stream to recover original data
//
// # Key Features
//
//   - Matrix Decoding: Uses (1, n, k) codes where n = 2^k - 1. Extracts k message
//     bits from n coefficients by computing XOR hash of coefficient positions.
//   - Permutative Straddling: Uses same Fisher-Yates permutation as embedding to
//     access coefficients in the correct order for extraction.
//   - Header Parsing: Extracts 32-bit header containing k parameter (8 bits) and
//     file size (23 bits) for proper message recovery.
//   - De-Zigzag Transformation: Applies JPEG de-zigzag table to access coefficients
//     in their natural 8x8 block positions.
//
// # Security Warning
//
// This package uses SHA1PRNG for pseudorandom number generation to maintain
// compatibility with the Java reference implementation. SHA1PRNG is NOT
// cryptographically secure by modern standards. The algorithm relies on SHA-1
// which has known collision vulnerabilities.
//
// DO NOT use this package for security-critical applications requiring
// cryptographic randomness. The PRNG is deterministic and predictable given
// the password/seed.
//
// This package is intended for:
//   - Digital forensics and steganography analysis
//   - Compatibility with existing F5-encoded images (e.g., PixelKnot)
//   - Research and educational purposes
//   - Applications where statistical undetectability is prioritized over
//     cryptographic security
//
// # Basic Usage
//
// Extracting a message from JPEG DCT coefficients:
//
//	import (
//	    "github.com/0verkilll/f5/extract"
//	    "github.com/0verkilll/fisheryates"
//	    "github.com/0verkilll/sha1"
//	)
//
//	// Create dependencies
//	hasher := sha1.NewSHA1(sha1.NewBigEndian())
//	permutator := fisheryates.NewFisherYates()
//
//	// Create extractor
//	extractor := extract.NewExtractor(hasher, permutator)
//
//	// Extract hidden message from JPEG DCT coefficients
//	result, err := extractor.Extract(coefficients, "password")
//	if err != nil {
//	    log.Fatal(err)
//	}
//
//	fmt.Printf("Extracted %d bytes with k=%d\n", result.FileSize, result.K)
//	fmt.Println(string(result.Data))
//
// # Advanced Options
//
// Using options for custom file size limits:
//
//	extractor := extract.NewExtractor(
//	    hasher,
//	    permutator,
//	    extract.WithMaxFileSize(50 * 1024 * 1024), // 50MB limit
//	)
//
// # Dependencies
//
// This package depends on the following sibling packages:
//   - securerandom: SHA1PRNG implementation for deterministic randomness
//   - fisheryates: Fisher-Yates shuffle for coefficient permutation
//   - sha1: SHA-1 hasher for PRNG seeding
//   - f5core: Shared constants and de-zigzag table
//   - f5coefficient: Coefficient bit extraction functions (via internal/coefficient)
//   - logger: Optional structured logging support (via internal/logx)
//   - i18n: Internationalized error messages
//
// # Reference
//
// Westfeld, A. (2001). F5 - A Steganographic Algorithm: High Capacity Despite
// Better Steganalysis. Lecture Notes in Computer Science, 2137, 289-302.
package extract
